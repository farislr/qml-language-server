package handler

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/owenrumney/go-lsp/lsp"
)

func (h *Handler) findSingletonDefinition(node, root *gotreesitter.Node, lang *gotreesitter.Language, content []byte, uri lsp.DocumentURI) (lsp.Location, bool) {
	if node == nil || node.Parent() == nil {
		return lsp.Location{}, false
	}
	member := node.Parent()
	if kind := member.Type(lang); kind != "member_expression" && kind != "nested_identifier" {
		return lsp.Location{}, false
	}
	object := member.ChildByFieldName("object", lang)
	if object == nil {
		return lsp.Location{}, false
	}
	text := func(n *gotreesitter.Node) string { return string(content[n.StartByte():n.EndByte()]) }
	if node == object && node.Type(lang) == "identifier" {
		name := text(node)
		if startsUpper(name) && !hasLocalJSBinding(node, lang, content, name) {
			return h.quickshellSingletonLocation(root, lang, content, uri, "", name, "")
		}
		return lsp.Location{}, false
	}
	if node != member.ChildByFieldName("property", lang) || node.Type(lang) != "property_identifier" {
		return lsp.Location{}, false
	}
	if object.Type(lang) == "identifier" {
		owner, name := text(object), text(node)
		if (!startsUpper(owner) && !startsUpper(name)) || hasLocalJSBinding(object, lang, content, owner) {
			return lsp.Location{}, false
		}
		if startsUpper(name) {
			if target, ok := h.quickshellSingletonLocation(root, lang, content, uri, owner, name, ""); ok {
				return target, true
			}
		}
		return h.quickshellSingletonLocation(root, lang, content, uri, "", owner, name)
	}
	if kind := object.Type(lang); kind == "member_expression" || kind == "nested_identifier" {
		alias := object.ChildByFieldName("object", lang)
		name := object.ChildByFieldName("property", lang)
		if alias != nil && alias.Type(lang) == "identifier" && name != nil && name.Type(lang) == "property_identifier" {
			qualifier, singleton := text(alias), text(name)
			if startsUpper(singleton) && !hasLocalJSBinding(alias, lang, content, qualifier) {
				return h.quickshellSingletonLocation(root, lang, content, uri, qualifier, singleton, text(node))
			}
		}
	}
	return lsp.Location{}, false
}

func (h *Handler) quickshellSingletonLocation(root *gotreesitter.Node, lang *gotreesitter.Language, content []byte, uri lsp.DocumentURI, alias, name, property string) (lsp.Location, bool) {
	path := uriToPath(uri)
	if path == "" || !startsUpper(name) {
		return lsp.Location{}, false
	}
	var shellRoot, target string
	for i := range root.NamedChildCount() {
		n := root.NamedChild(i)
		if n.Type(lang) != "ui_import" {
			continue
		}
		qualifier := n.ChildByFieldName("alias", lang)
		if (qualifier == nil && alias != "") || (qualifier != nil && string(content[qualifier.StartByte():qualifier.EndByte()]) != alias) {
			continue
		}
		source := n.ChildByFieldName("source", lang)
		if source == nil || source.Type(lang) == "string" {
			continue
		}
		module := string(content[source.StartByte():source.EndByte()])
		subdir, nested := strings.CutPrefix(module, "qs.")
		if module == "qs" {
			subdir = ""
		} else if !nested || strings.ContainsAny(subdir, "/\\") {
			continue
		}
		if shellRoot == "" {
			shellRoot = quickshellRoot(filepath.Dir(path))
			if shellRoot == "" {
				return lsp.Location{}, false
			}
		}
		dir := strings.ReplaceAll(subdir, ".", string(filepath.Separator))
		candidate := filepath.Join(shellRoot, dir, name+".qml")
		if candidate == target {
			continue
		}
		if info, err := os.Stat(candidate); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if target != "" {
			return lsp.Location{}, false
		}
		target = candidate
	}
	if target == "" {
		return lsp.Location{}, false
	}
	targetURI := pathToURI(target)
	var data []byte
	if doc, ok := h.getDocument(targetURI); ok {
		data = []byte(doc)
	} else {
		var err error
		data, err = os.ReadFile(target)
		if err != nil {
			return lsp.Location{}, false
		}
	}
	tree, err := gotreesitter.NewParser(lang).Parse(data)
	if err != nil || tree == nil {
		return lsp.Location{}, false
	}
	defer tree.Release()
	return singletonLocation(tree.RootNode(), lang, data, targetURI, property)
}

func quickshellRoot(dir string) string {
	for {
		if fileExists(filepath.Join(dir, "shell.qml")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func singletonLocation(root *gotreesitter.Node, lang *gotreesitter.Language, content []byte, uri lsp.DocumentURI, property string) (lsp.Location, bool) {
	if root == nil {
		return lsp.Location{}, false
	}
	object := root.ChildByFieldName("root", lang)
	if object == nil || object.Type(lang) != "ui_object_definition" {
		return lsp.Location{}, false
	}
	for i := range root.NamedChildCount() {
		n := root.NamedChild(i)
		if n.Type(lang) != "ui_pragma" {
			continue
		}
		name := n.ChildByFieldName("name", lang)
		if name == nil || string(content[name.StartByte():name.EndByte()]) != "Singleton" {
			continue
		}
		target := object.ChildByFieldName("type_name", lang)
		if property != "" {
			target = propertyInInitializer(object.ChildByFieldName("initializer", lang), lang, content, property)
		}
		if target != nil {
			return nodeLocation(uri, content, target), true
		}
		break
	}
	return lsp.Location{}, false
}
