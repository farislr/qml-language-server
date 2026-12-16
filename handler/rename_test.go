package handler

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/owenrumney/go-lsp/lsp"
)

// posOf returns the LSP position of the nth (0-based) occurrence of needle.
func posOf(t *testing.T, doc, needle string, nth int) lsp.Position {
	t.Helper()
	idx := -1
	for i := range nth + 1 {
		j := strings.Index(doc[idx+1:], needle)
		if j < 0 {
			t.Fatalf("needle %q occurrence %d not found", needle, i)
		}
		idx += 1 + j
	}
	line := strings.Count(doc[:idx], "\n")
	char := idx - (strings.LastIndex(doc[:idx], "\n") + 1)
	return lsp.Position{Line: line, Character: char}
}

// applyRenameEdits applies edits to doc and returns the resulting source.
func applyRenameEdits(t *testing.T, doc string, edits []lsp.TextEdit) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	offsets := func(p lsp.Position) int {
		off := 0
		for i := 0; i < p.Line; i++ {
			off += len(lines[i]) + 1
		}
		return off + p.Character
	}
	type span struct {
		start, end int
		text       string
	}
	spans := make([]span, 0, len(edits))
	for _, e := range edits {
		spans = append(spans, span{offsets(e.Range.Start), offsets(e.Range.End), e.NewText})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start > spans[j].start })
	out := doc
	for _, s := range spans {
		out = out[:s.start] + s.text + out[s.end:]
	}
	return out
}

// dropColonSpace removes the space after ':' so assertions tolerate
// `x: y` vs `x:y` while still pinning the renamed identifiers.
func dropColonSpace(s string) string {
	return strings.ReplaceAll(s, ": ", ":")
}

func renameEdits(t *testing.T, h *Handler, doc string, uri lsp.DocumentURI, pos lsp.Position, newName string) ([]lsp.TextEdit, string) {
	t.Helper()
	edit, err := h.Rename(context.Background(), &lsp.RenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		},
		NewName: newName,
	})
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if edit == nil {
		t.Fatal("expected non-nil WorkspaceEdit")
	}
	edits := edit.Changes[uri]
	if len(edits) == 0 {
		t.Fatal("expected at least one edit")
	}
	return edits, applyRenameEdits(t, doc, edits)
}

func TestPrepareRenameOnIdentifier(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    id: root\n    width: root.height\n}\n"
	h := newTestHandler(t, "test://rename.qml", doc)

	res, err := h.PrepareRename(context.Background(), &lsp.PrepareRenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://rename.qml"},
			Position:     lsp.Position{Line: 3, Character: 9},
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	if res == nil {
		t.Fatal("expected non-nil PrepareRenameResult on identifier")
	}
	if res.Placeholder != "root" {
		t.Errorf("placeholder = %q, want %q", res.Placeholder, "root")
	}
}

func TestPrepareRenameOnNonIdentifierIsNil(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    width: 100\n}\n"
	h := newTestHandler(t, "test://rename2.qml", doc)

	res, err := h.PrepareRename(context.Background(), &lsp.PrepareRenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://rename2.qml"},
			Position:     lsp.Position{Line: 3, Character: 13},
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	if res != nil {
		t.Errorf("expected nil result on number literal, got %+v", res)
	}
}

func TestRenameSkipsObjectKeyInJSFunction(t *testing.T) {
	doc := "import QtQuick\n\nItem {\n    function f() { const x = 1; return { x: x }; }\n}\n"
	h := newTestHandler(t, "test://rename4.qml", doc)

	// Character 25 is the `x` in `const x = 1`; character 41 is the object
	// key `x` in `{ x: x }`; character 44 is the value `x`.
	edit, err := h.Rename(context.Background(), &lsp.RenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://rename4.qml"},
			Position:     lsp.Position{Line: 3, Character: 25},
		},
		NewName: "y",
	})
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if edit == nil {
		t.Fatal("expected non-nil WorkspaceEdit")
	}
	edits := edit.Changes["test://rename4.qml"]
	if len(edits) != 2 {
		t.Fatalf("expected exactly 2 edits for `x`, got %d: %+v", len(edits), edits)
	}
	want := []lsp.Range{
		{Start: lsp.Position{Line: 3, Character: 25}, End: lsp.Position{Line: 3, Character: 26}},
		{Start: lsp.Position{Line: 3, Character: 44}, End: lsp.Position{Line: 3, Character: 45}},
	}
	for i, e := range edits {
		if e.NewText != "y" {
			t.Errorf("edit %d NewText = %q, want %q", i, e.NewText, "y")
		}
		if e.Range != want[i] {
			t.Errorf("edit %d range = %v, want %v", i, e.Range, want[i])
		}
	}
}

func TestPrepareRenameOnObjectKeyIsNil(t *testing.T) {
	doc := "import QtQuick\n\nItem {\n    function f() { const x = 1; return { x: x }; }\n}\n"
	h := newTestHandler(t, "test://rename5.qml", doc)

	// Character 41 is the object key `x` in `{ x: x }`.
	res, err := h.PrepareRename(context.Background(), &lsp.PrepareRenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://rename5.qml"},
			Position:     lsp.Position{Line: 3, Character: 41},
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	if res != nil {
		t.Errorf("expected nil result on object key, got %+v", res)
	}
}

func TestRenameProducesEditsAtAllOccurrences(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    id: root\n    width: root.height\n    Text {\n        text: root.color\n    }\n}\n"
	h := newTestHandler(t, "test://rename3.qml", doc)

	edit, err := h.Rename(context.Background(), &lsp.RenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://rename3.qml"},
			Position:     lsp.Position{Line: 3, Character: 9},
		},
		NewName: "container",
	})
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if edit == nil {
		t.Fatal("expected non-nil WorkspaceEdit")
	}
	edits, ok := edit.Changes["test://rename3.qml"]
	if !ok {
		t.Fatal("expected edits for the document URI")
	}
	if len(edits) < 3 {
		t.Errorf("expected at least 3 edits for `root`, got %d", len(edits))
	}
	for _, e := range edits {
		if e.NewText != "container" {
			t.Errorf("edit NewText = %q, want %q", e.NewText, "container")
		}
	}
}

const objShorthandDoc = "Item {\n    function f() {\n        const widgetAlias = 1;\n        return { widgetAlias };\n    }\n}\n"

const destructuringDoc = "Item {\n    function f(value) {\n        const { widgetAlias } = value;\n        return widgetAlias;\n    }\n}\n"

const destructuringDefaultDoc = "Item {\n    function f(value) {\n        const { widgetAlias = 1 } = value;\n        return widgetAlias;\n    }\n}\n"

const destructuringExplicitKeyDoc = "Item {\n    function f(value) {\n        const { widgetAlias: other } = value;\n        return other;\n    }\n}\n"

func TestRenameObjectShorthandExpandsToKeyValuePair(t *testing.T) {
	h := newTestHandler(t, "test://shorthand.qml", objShorthandDoc)

	edits, result := renameEdits(t, h, objShorthandDoc, "test://shorthand.qml", posOf(t, objShorthandDoc, "widgetAlias", 0), "renamed")
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits (declaration + shorthand), got %d: %+v", len(edits), edits)
	}
	want := "Item {\n    function f() {\n        const renamed = 1;\n        return { widgetAlias: renamed };\n    }\n}\n"
	if dropColonSpace(result) != dropColonSpace(want) {
		t.Errorf("renamed source =\n%s\nwant\n%s", result, want)
	}
}

func TestRenameFromObjectShorthandRenamesVariableOccurrences(t *testing.T) {
	h := newTestHandler(t, "test://shorthand2.qml", objShorthandDoc)

	edits, result := renameEdits(t, h, objShorthandDoc, "test://shorthand2.qml", posOf(t, objShorthandDoc, "widgetAlias", 1), "renamed")
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits (declaration + shorthand), got %d: %+v", len(edits), edits)
	}
	want := "Item {\n    function f() {\n        const renamed = 1;\n        return { widgetAlias: renamed };\n    }\n}\n"
	if dropColonSpace(result) != dropColonSpace(want) {
		t.Errorf("renamed source =\n%s\nwant\n%s", result, want)
	}
}

func TestRenameDestructuringShorthandPreservesPropertyName(t *testing.T) {
	h := newTestHandler(t, "test://destruct.qml", destructuringDoc)

	edits, result := renameEdits(t, h, destructuringDoc, "test://destruct.qml", posOf(t, destructuringDoc, "widgetAlias", 0), "renamed")
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits (binding + usage), got %d: %+v", len(edits), edits)
	}
	want := "Item {\n    function f(value) {\n        const { widgetAlias: renamed } = value;\n        return renamed;\n    }\n}\n"
	if dropColonSpace(result) != dropColonSpace(want) {
		t.Errorf("renamed source =\n%s\nwant\n%s", result, want)
	}
}

func TestRenameDestructuringShorthandWithDefaultLeavesDefaultOutside(t *testing.T) {
	h := newTestHandler(t, "test://destructdefault.qml", destructuringDefaultDoc)

	start := posOf(t, destructuringDefaultDoc, "widgetAlias", 0)
	edits, result := renameEdits(t, h, destructuringDefaultDoc, "test://destructdefault.qml", start, "renamed")
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits (binding + usage), got %d: %+v", len(edits), edits)
	}
	// The replaced range must cover only the identifier, leaving ` = 1` intact.
	end := lsp.Position{Line: start.Line, Character: start.Character + len("widgetAlias")}
	found := false
	for _, e := range edits {
		if e.Range.Start == start && e.Range.End == end {
			found = true
		}
	}
	if !found {
		t.Errorf("no edit covering exactly the identifier %v-%v: %+v", start, end, edits)
	}
	want := "Item {\n    function f(value) {\n        const { widgetAlias: renamed = 1 } = value;\n        return renamed;\n    }\n}\n"
	if dropColonSpace(result) != dropColonSpace(want) {
		t.Errorf("renamed source =\n%s\nwant\n%s", result, want)
	}
}

func TestRenameDestructuringExplicitKeyIsPreserved(t *testing.T) {
	h := newTestHandler(t, "test://destructkey.qml", destructuringExplicitKeyDoc)

	edits, result := renameEdits(t, h, destructuringExplicitKeyDoc, "test://destructkey.qml", posOf(t, destructuringExplicitKeyDoc, "other", 0), "renamed")
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits (binding + usage), got %d: %+v", len(edits), edits)
	}
	want := "Item {\n    function f(value) {\n        const { widgetAlias: renamed } = value;\n        return renamed;\n    }\n}\n"
	if dropColonSpace(result) != dropColonSpace(want) {
		t.Errorf("renamed source =\n%s\nwant\n%s", result, want)
	}
}

func TestPrepareRenameOnObjectShorthand(t *testing.T) {
	h := newTestHandler(t, "test://prepshorthand.qml", objShorthandDoc)

	res, err := h.PrepareRename(context.Background(), &lsp.PrepareRenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://prepshorthand.qml"},
			Position:     posOf(t, objShorthandDoc, "widgetAlias", 1),
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	if res == nil {
		t.Fatal("expected non-nil PrepareRenameResult on object shorthand")
	}
	if res.Placeholder != "widgetAlias" {
		t.Errorf("placeholder = %q, want %q", res.Placeholder, "widgetAlias")
	}
}

func TestPrepareRenameOnDestructuringShorthand(t *testing.T) {
	h := newTestHandler(t, "test://prepdestruct.qml", destructuringDoc)

	res, err := h.PrepareRename(context.Background(), &lsp.PrepareRenameParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://prepdestruct.qml"},
			Position:     posOf(t, destructuringDoc, "widgetAlias", 0),
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	if res == nil {
		t.Fatal("expected non-nil PrepareRenameResult on destructuring shorthand")
	}
	if res.Placeholder != "widgetAlias" {
		t.Errorf("placeholder = %q, want %q", res.Placeholder, "widgetAlias")
	}
}

func TestReferencesIncludeShorthandOccurrences(t *testing.T) {
	h := newTestHandler(t, "test://refshort.qml", objShorthandDoc)

	locs, err := h.References(context.Background(), &lsp.ReferenceParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://refshort.qml"},
			Position:     posOf(t, objShorthandDoc, "widgetAlias", 0),
		},
	})
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(locs) != 2 {
		t.Fatalf("expected 2 references (declaration + shorthand), got %d: %+v", len(locs), locs)
	}
	want := []lsp.Range{
		{Start: posOf(t, objShorthandDoc, "widgetAlias", 0), End: lsp.Position{Line: 2, Character: 25}},
		{Start: posOf(t, objShorthandDoc, "widgetAlias", 1), End: lsp.Position{Line: 3, Character: 28}},
	}
	for i, loc := range locs {
		if loc.URI != "test://refshort.qml" {
			t.Errorf("reference %d URI = %q, want test://refshort.qml", i, loc.URI)
		}
	}
	assertRangesPresent(t, "references", locRanges(locs), want)
}

func TestDocumentHighlightIncludesShorthandOccurrences(t *testing.T) {
	h := newTestHandler(t, "test://hlshort.qml", objShorthandDoc)

	hls, err := h.DocumentHighlight(context.Background(), &lsp.DocumentHighlightParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://hlshort.qml"},
			Position:     posOf(t, objShorthandDoc, "widgetAlias", 0),
		},
	})
	if err != nil {
		t.Fatalf("DocumentHighlight: %v", err)
	}
	if len(hls) != 2 {
		t.Fatalf("expected 2 highlights (declaration + shorthand), got %d: %+v", len(hls), hls)
	}
	want := []lsp.Range{
		{Start: posOf(t, objShorthandDoc, "widgetAlias", 0), End: lsp.Position{Line: 2, Character: 25}},
		{Start: posOf(t, objShorthandDoc, "widgetAlias", 1), End: lsp.Position{Line: 3, Character: 28}},
	}
	got := make([]lsp.Range, 0, len(hls))
	for _, hl := range hls {
		got = append(got, hl.Range)
	}
	assertRangesPresent(t, "highlights", got, want)
}

func TestReferencesIncludeDestructuringShorthandOccurrences(t *testing.T) {
	h := newTestHandler(t, "test://refdestruct.qml", destructuringDoc)

	locs, err := h.References(context.Background(), &lsp.ReferenceParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://refdestruct.qml"},
			Position:     posOf(t, destructuringDoc, "widgetAlias", 1),
		},
	})
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(locs) != 2 {
		t.Fatalf("expected 2 references (binding + usage), got %d: %+v", len(locs), locs)
	}
	want := []lsp.Range{
		{Start: posOf(t, destructuringDoc, "widgetAlias", 0), End: lsp.Position{Line: 2, Character: 27}},
		{Start: posOf(t, destructuringDoc, "widgetAlias", 1), End: lsp.Position{Line: 3, Character: 26}},
	}
	assertRangesPresent(t, "references", locRanges(locs), want)
}

func TestDocumentHighlightIncludesDestructuringShorthandOccurrences(t *testing.T) {
	h := newTestHandler(t, "test://hldestruct.qml", destructuringDoc)

	hls, err := h.DocumentHighlight(context.Background(), &lsp.DocumentHighlightParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://hldestruct.qml"},
			Position:     posOf(t, destructuringDoc, "widgetAlias", 1),
		},
	})
	if err != nil {
		t.Fatalf("DocumentHighlight: %v", err)
	}
	if len(hls) != 2 {
		t.Fatalf("expected 2 highlights (binding + usage), got %d: %+v", len(hls), hls)
	}
	want := []lsp.Range{
		{Start: posOf(t, destructuringDoc, "widgetAlias", 0), End: lsp.Position{Line: 2, Character: 27}},
		{Start: posOf(t, destructuringDoc, "widgetAlias", 1), End: lsp.Position{Line: 3, Character: 26}},
	}
	got := make([]lsp.Range, 0, len(hls))
	for _, hl := range hls {
		got = append(got, hl.Range)
	}
	assertRangesPresent(t, "highlights", got, want)
}

// locRanges extracts the ranges of reference locations.
func locRanges(locs []lsp.Location) []lsp.Range {
	out := make([]lsp.Range, 0, len(locs))
	for _, l := range locs {
		out = append(out, l.Range)
	}
	return out
}

// assertRangesPresent checks that every wanted range appears in got.
func assertRangesPresent(t *testing.T, what string, got, want []lsp.Range) {
	t.Helper()
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s missing range %v; got %v", what, w, got)
		}
	}
}

func TestHoverOnDestructuredNameShowsIdentifier(t *testing.T) {
	h := newTestHandler(t, "test://hoverdestruct.qml", destructuringDoc)

	hv, err := h.Hover(context.Background(), &lsp.HoverParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://hoverdestruct.qml"},
			Position:     posOf(t, destructuringDoc, "widgetAlias", 0),
		},
	})
	if err != nil {
		t.Fatalf("Hover: %v", err)
	}
	if hv == nil {
		t.Fatal("expected non-nil Hover on destructured name")
	}
	want := "**Identifier:** `widgetAlias`"
	if hv.Contents.Value != want {
		t.Errorf("hover = %q, want %q", hv.Contents.Value, want)
	}
}
