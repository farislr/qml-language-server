package handler

import "github.com/odvcencio/gotreesitter"

// hasLocalJSBinding checks whether a JavaScript binding hides an imported name.
func hasLocalJSBinding(use *gotreesitter.Node, lang *gotreesitter.Language, content []byte, name string) bool {
	binds := func(n *gotreesitter.Node) bool { return jsPatternBinds(n, lang, content, name) }
	child := use
	for scope := use.Parent(); scope != nil; child, scope = scope, scope.Parent() {
		kind := scope.Type(lang)
		if isJSFunction(kind) {
			functionName := scope.ChildByFieldName("name", lang)
			if kind == "method_definition" && child == functionName {
				// Computed method names run in the surrounding scope.
				continue
			}
			if (kind != "method_definition" && binds(functionName)) ||
				binds(scope.ChildByFieldName("parameter", lang)) || binds(scope.ChildByFieldName("parameters", lang)) {
				return true
			}
			// Defaults in the parameter list cannot see var declarations in the body.
			if child == scope.ChildByFieldName("body", lang) && jsHasVarBinding(child, lang, binds) {
				return true
			}
			continue
		}
		switch kind {
		case "statement_block", "switch_body":
			if jsHasLexicalBinding(scope, lang, binds) {
				return true
			}
		case "catch_clause":
			if binds(scope.ChildByFieldName("parameter", lang)) {
				return true
			}
		case "for_statement":
			if n := scope.ChildByFieldName("initializer", lang); n != nil && n.Type(lang) == "lexical_declaration" && binds(n) {
				return true
			}
		case "for_in_statement":
			if n := scope.ChildByFieldName("kind", lang); n != nil && n.Type(lang) != "var" && binds(scope.ChildByFieldName("left", lang)) {
				return true
			}
		case "class", "class_declaration":
			if binds(scope.ChildByFieldName("name", lang)) {
				return true
			}
		case "class_static_block":
			if jsHasVarBinding(child, lang, binds) {
				return true
			}
		case "ui_binding", "ui_property":
			return jsHasVarBinding(child, lang, binds)
		case "ui_object_initializer":
			return false
		}
	}
	return false
}

func isJSFunction(kind string) bool {
	switch kind {
	case "function_declaration", "function_expression", "arrow_function", "method_definition",
		"generator_function", "generator_function_declaration":
		return true
	}
	return false
}

func jsHasLexicalBinding(scope *gotreesitter.Node, lang *gotreesitter.Language, binds func(*gotreesitter.Node) bool) bool {
	for i := range scope.NamedChildCount() {
		n := scope.NamedChild(i)
		switch n.Type(lang) {
		case "lexical_declaration":
			if binds(n) {
				return true
			}
		case "function_declaration", "generator_function_declaration", "class_declaration":
			if binds(n.ChildByFieldName("name", lang)) {
				return true
			}
		case "switch_case", "switch_default":
			if jsHasLexicalBinding(n, lang, binds) {
				return true
			}
		}
	}
	return false
}

func jsHasVarBinding(body *gotreesitter.Node, lang *gotreesitter.Language, binds func(*gotreesitter.Node) bool) bool {
	found := false
	walkTree(body, func(n *gotreesitter.Node) bool {
		kind := n.Type(lang)
		if found || isJSFunction(kind) || kind == "class_static_block" {
			return false
		}
		switch kind {
		case "variable_declaration":
			found = binds(n)
			return false
		case "for_in_statement":
			if keyword := n.ChildByFieldName("kind", lang); keyword != nil && keyword.Type(lang) == "var" {
				found = binds(n.ChildByFieldName("left", lang))
			}
		}
		return !found
	})
	return found
}

func jsPatternBinds(node *gotreesitter.Node, lang *gotreesitter.Language, content []byte, name string) bool {
	if node == nil {
		return false
	}
	var field string
	switch node.Type(lang) {
	case "identifier", "shorthand_property_identifier_pattern":
		return string(content[node.StartByte():node.EndByte()]) == name
	case "variable_declarator":
		field = "name"
	case "required_parameter", "optional_parameter":
		field = "pattern"
	case "assignment_pattern", "object_assignment_pattern":
		field = "left"
	case "pair_pattern":
		field = "value"
	case "lexical_declaration", "variable_declaration", "formal_parameters", "object_pattern", "array_pattern", "rest_pattern":
		for i := range node.NamedChildCount() {
			if jsPatternBinds(node.NamedChild(i), lang, content, name) {
				return true
			}
		}
		return false
	default:
		return false
	}
	return jsPatternBinds(node.ChildByFieldName(field, lang), lang, content, name)
}
