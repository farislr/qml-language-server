package handler

import (
	"context"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/owenrumney/go-lsp/lsp"
)

func (h *Handler) Definition(_ context.Context, params *lsp.DefinitionParams) ([]lsp.Location, error) {
	uri := params.TextDocument.URI
	doc, ok := h.getDocument(uri)
	if !ok || h.parser == nil {
		return nil, nil
	}

	tree := h.parser.GetTree(uri)
	if tree == nil {
		return nil, nil
	}
	root := tree.RootNode()
	if root == nil {
		return nil, nil
	}

	lang := h.parser.Language()
	content := []byte(doc)
	offset := positionToByte(content, params.Position)
	node := findSmallestNodeAt(root, offset, lang)
	if node == nil {
		return nil, nil
	}

	// At the first character of a name, the cursor can land on the preceding dot.
	propertyNode := node
	if node.EndByte() == offset && isWordByte(contentByteAt(content, offset)) {
		propertyNode = findSmallestNodeAt(root, offset+1, lang)
	}
	if target := findPropertyDefinition(propertyNode, root, lang, content); target != nil {
		return []lsp.Location{nodeLocation(uri, content, target)}, nil
	}
	if target, ok := h.findSingletonDefinition(propertyNode, root, lang, content, uri); ok {
		return []lsp.Location{target}, nil
	}
	return findDefinition(node, lang, content, root, uri), nil
}

func findPropertyDefinition(node, root *gotreesitter.Node, lang *gotreesitter.Language, content []byte) *gotreesitter.Node {
	if node == nil {
		return nil
	}
	switch node.Type(lang) {
	case "property_identifier":
		member := node.Parent()
		if member == nil || member.ChildByFieldName("property", lang) != node {
			return nil
		}
		receiver := member.ChildByFieldName("object", lang)
		if receiver == nil || receiver.Type(lang) != "identifier" {
			return nil
		}
		id := string(content[receiver.StartByte():receiver.EndByte()])
		name := string(content[node.StartByte():node.EndByte()])
		scope := propertyComponentScope(node, root, lang, content)
		var target *gotreesitter.Node
		walkTree(scope, func(n *gotreesitter.Node) bool {
			if target != nil || (n != scope && isPropertyComponentBoundary(n, lang, content)) {
				return false
			}
			if n.Type(lang) == "ui_binding" && bindingName(n, lang, content) == "id" &&
				bindingValueIdentifier(n, lang, content) == id {
				target = propertyInInitializer(enclosingInitializer(n, lang), lang, content, name)
			}
			return target == nil
		})
		return target
	case "identifier":
		return findUnqualifiedPropertyDefinition(node, lang, content, string(content[node.StartByte():node.EndByte()]))
	}
	return nil
}

func findUnqualifiedPropertyDefinition(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, name string) *gotreesitter.Node {
	child := node
	for n := node.Parent(); n != nil; child, n = n, n.Parent() {
		switch n.Type(lang) {
		case "ui_binding":
			binding := n.ChildByFieldName("name", lang)
			if binding == node && name != "id" {
				return propertyInInitializer(enclosingInitializer(n, lang), lang, content, name)
			}
			if n.ChildByFieldName("value", lang) == child && bindingName(n, lang, content) != "id" {
				return findEnclosingProperty(n, lang, content, name)
			}
			return nil
		case "ui_property":
			if n.ChildByFieldName("value", lang) == child {
				return findEnclosingProperty(n, lang, content, name)
			}
			return nil
		case "statement_block", "arrow_function", "function_expression", "generator_function",
			"member_expression", "nested_identifier", "ui_object_initializer":
			return nil
		}
	}
	return nil
}

func findEnclosingProperty(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, name string) *gotreesitter.Node {
	for n := node.Parent(); n != nil; n = n.Parent() {
		if isPropertyComponentBoundary(n, lang, content) {
			break
		}
		if n.Type(lang) == "ui_object_initializer" {
			if target := propertyInInitializer(n, lang, content, name); target != nil {
				return target
			}
		}
	}
	return nil
}

func enclosingInitializer(node *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	for n := node.Parent(); n != nil; n = n.Parent() {
		if n.Type(lang) == "ui_object_initializer" {
			return n
		}
	}
	return nil
}

func propertyInInitializer(initializer *gotreesitter.Node, lang *gotreesitter.Language, content []byte, name string) *gotreesitter.Node {
	if initializer == nil {
		return nil
	}
	for i := range initializer.NamedChildCount() {
		n := initializer.NamedChild(i)
		if n.Type(lang) != "ui_property" {
			continue
		}
		if declaration := n.ChildByFieldName("name", lang); declaration != nil &&
			string(content[declaration.StartByte():declaration.EndByte()]) == name {
			return declaration
		}
	}
	return nil
}

func propertyComponentScope(node, root *gotreesitter.Node, lang *gotreesitter.Language, content []byte) *gotreesitter.Node {
	for n := node.Parent(); n != nil; n = n.Parent() {
		if isPropertyComponentBoundary(n, lang, content) {
			return n
		}
	}
	return root
}

func isPropertyComponentBoundary(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte) bool {
	switch node.Type(lang) {
	case "ui_inline_component":
		return true
	case "ui_object_definition":
		return objectDefinitionTypeName(node, lang, content) == "Component"
	default:
		return false
	}
}

func findDefinition(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, root *gotreesitter.Node, uri lsp.DocumentURI) []lsp.Location {
	nodeType := node.Type(lang)

	switch nodeType {
	case "identifier":
		return findIdentifierDefinition(node, lang, content, root, uri)
	case "ui_object_definition":
		return findComponentDefinition(node, lang, content, root, uri)
	}
	return nil
}

func findIdentifierDefinition(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, root *gotreesitter.Node, uri lsp.DocumentURI) []lsp.Location {
	parent := node.Parent()
	if parent == nil {
		return nil
	}

	text := string(content[node.StartByte():node.EndByte()])

	switch parent.Type(lang) {
	case "nested_identifier":
		if target := findKeywordTarget(text, node, lang, root); target != nil {
			return []lsp.Location{nodeLocation(uri, content, target)}
		}
	case "ui_binding":
		if target := findKeywordTarget(text, node, lang, root); target != nil {
			return []lsp.Location{nodeLocation(uri, content, target)}
		}
	case "expression_statement":
		if target := findKeywordTarget(text, node, lang, root); target != nil {
			return []lsp.Location{nodeLocation(uri, content, target)}
		}
	case "ui_object_definition":
		return findComponentDefinition(node, lang, content, root, uri)
	case "ui_object_binding":
		bindingText := string(content[parent.StartByte():parent.EndByte()])
		if idName := extractIdFromBinding(bindingText); idName != "" {
			return findIdDeclarations(idName, root, lang, content, uri)
		}
	}
	return nil
}

// findKeywordTarget resolves implicit QML identifiers (`parent`, `this`,
// `root`) to their enclosing ui_object_definition.
func findKeywordTarget(text string, node *gotreesitter.Node, lang *gotreesitter.Language, root *gotreesitter.Node) *gotreesitter.Node {
	switch text {
	case "parent", "this", "root":
		return findEnclosingObject(node, lang)
	}
	return nil
}

func findEnclosingObject(node *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	const maxDepth = 64
	current := node.Parent()
	for i := 0; current != nil && i < maxDepth; i++ {
		if current.Type(lang) == "ui_object_definition" {
			return current
		}
		current = current.Parent()
	}
	return nil
}

func extractIdFromBinding(bindingText string) string {
	idx := strings.Index(bindingText, ":")
	if idx < 0 {
		return ""
	}
	key := strings.TrimSpace(bindingText[:idx])
	if key != "id" {
		return ""
	}
	return strings.TrimSpace(bindingText[idx+1:])
}

func findIdDeclarations(idName string, root *gotreesitter.Node, lang *gotreesitter.Language, content []byte, uri lsp.DocumentURI) []lsp.Location {
	var locations []lsp.Location
	walkTree(root, func(n *gotreesitter.Node) bool {
		if n.Type(lang) != "ui_object_binding" {
			return true
		}
		text := string(content[n.StartByte():n.EndByte()])
		if extractIdFromBinding(text) == idName {
			locations = append(locations, nodeLocation(uri, content, n))
			return false
		}
		return true
	})
	return locations
}

func findComponentDefinition(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, root *gotreesitter.Node, uri lsp.DocumentURI) []lsp.Location {
	name := string(content[node.StartByte():node.EndByte()])
	sym, ok := lookupSymbol(name)
	if !ok {
		return nil
	}
	// Workspace components resolve to their .qml file. Use the start of the
	// file as the target range — editors navigate to the top of the file.
	if sym.Category == "workspace" {
		if target := LookupWorkspaceURI(name); target != "" {
			return []lsp.Location{{URI: target, Range: lsp.Range{}}}
		}
		return nil
	}
	if sym.Module == "" {
		return nil
	}
	return findImportForModule(root, lang, content, sym.Module, uri)
}

func findImportForModule(root *gotreesitter.Node, lang *gotreesitter.Language, content []byte, module string, uri lsp.DocumentURI) []lsp.Location {
	base := module
	if idx := strings.Index(module, "."); idx > 0 {
		base = module[:idx]
	}
	var locations []lsp.Location
	walkTree(root, func(n *gotreesitter.Node) bool {
		if n.Type(lang) != "ui_import" {
			return true
		}
		if strings.Contains(string(content[n.StartByte():n.EndByte()]), base) {
			locations = append(locations, nodeLocation(uri, content, n))
			return false
		}
		return true
	})
	return locations
}

// walkTree does a pre-order walk; visit returns false to stop descending into
// this subtree.
func walkTree(node *gotreesitter.Node, visit func(*gotreesitter.Node) bool) {
	if node == nil {
		return
	}
	if !visit(node) {
		return
	}
	for i := 0; i < node.ChildCount(); i++ {
		walkTree(node.Child(i), visit)
	}
}
