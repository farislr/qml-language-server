package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/owenrumney/go-lsp/lsp"
)

func TestDefinitionResolvesImplicitKeyword(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    Text {\n        anchors.fill: parent\n    }\n}\n"
	h := newTestHandler(t, "test://parent.qml", doc)

	// Cursor on `parent` (line 4, col 22). Implicit keywords (`parent`, `this`,
	// `root`) resolve to the nearest enclosing ui_object_definition. The
	// keyword is a child of a ui_binding, so the immediate enclosing object —
	// Text on line 3 — is what gets returned.
	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://parent.qml"},
			Position:     lsp.Position{Line: 4, Character: 22},
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 {
		t.Fatalf("expected one location, got %d", len(locs))
	}
	if locs[0].Range.Start.Line != 3 {
		t.Errorf("expected parent to point to enclosing Text on line 3, got line %d", locs[0].Range.Start.Line)
	}
}

func TestDefinitionResolvesIdReference(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    id: root\n    Text {\n        color: root.color\n    }\n}\n"
	h := newTestHandler(t, "test://id.qml", doc)

	// Cursor on `root` inside the binding `id: root` (line 3).
	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://id.qml"},
			Position:     lsp.Position{Line: 3, Character: 9},
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 {
		t.Fatalf("expected one location for id binding, got %d", len(locs))
	}
}

func TestDefinitionOnUnknownReturnsEmpty(t *testing.T) {
	doc := "import QtQuick\n\nRectangle {\n    width: 100\n}\n"
	h := newTestHandler(t, "test://unknown.qml", doc)

	// Position on whitespace — node is not an identifier, no definition.
	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://unknown.qml"},
			Position:     lsp.Position{Line: 1, Character: 0},
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 0 {
		t.Errorf("expected no locations, got %d", len(locs))
	}
}

func TestDefinitionJumpsToWorkspaceComponent(t *testing.T) {
	// Simulate the workspace index having indexed MyWidget.qml by registering
	// the component URI directly. The registry is shared package state, so
	// tests must register unique names to avoid cross-test leakage.
	targetURI := lsp.DocumentURI("file:///tmp/workspace/MyTestWidgetXYZ.qml")
	registerSymbols(QMLSymbol{
		Label:    "MyTestWidgetXYZ",
		Category: "workspace",
	})
	recordWorkspaceURI("MyTestWidgetXYZ", targetURI)

	doc := "import QtQuick\n\nMyTestWidgetXYZ {}\n"
	h := newTestHandler(t, "test://use.qml", doc)

	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://use.qml"},
			Position:     lsp.Position{Line: 2, Character: 5}, // inside MyTestWidgetXYZ
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 {
		t.Fatalf("expected one location, got %d", len(locs))
	}
	if locs[0].URI != targetURI {
		t.Errorf("URI = %q, want %q", locs[0].URI, targetURI)
	}
}

func TestDefinitionWorkspaceWithoutURIReturnsEmpty(t *testing.T) {
	// A workspace-category symbol with no recorded URI (shouldn't happen in
	// practice but guards against a stale registry entry) must not crash
	// or return a zero-URI location.
	registerSymbols(QMLSymbol{
		Label:    "OrphanedWidgetABC",
		Category: "workspace",
	})
	// Deliberately do not call recordWorkspaceURI.

	doc := "import QtQuick\n\nOrphanedWidgetABC {}\n"
	h := newTestHandler(t, "test://orphan.qml", doc)

	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: "test://orphan.qml"},
			Position:     lsp.Position{Line: 2, Character: 5},
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 0 {
		t.Errorf("expected no locations for orphaned workspace symbol, got %d", len(locs))
	}
}

func TestDefinitionJumpsToPropertyDeclaration(t *testing.T) {
	const doc = `import QtQuick

Item {
    id: root
    property int count: 1
    property alias outerCount: root.count
    property int copy:count + 1

    Item {
        id: child
        property int count: 2
        property int ownCopy: count
        property int rootCopy: root.count
        property int childCopy: child.count
        property int unknownCopy: other.count
        property int aliasCopy: root.outerCount
    }

    Item {
        property int inheritedCopy: count
        count: 3
    }

    Item {
        property int x;
        x: 4
    }

    component Inner: Item {
        id: root
        property int count: 5
        property int innerCopy: root.count
    }
}
`
	const uri = "test://property-definition.qml"
	h := newTestHandler(t, uri, doc)
	for _, tc := range []struct {
		name string
		use  string
		decl string
	}{
		{"bare expression", "copy:|count", "count: 1"},
		{"nearest object", "ownCopy: |count", "count: 2"},
		{"enclosing object", "inheritedCopy: |count", "count: 1"},
		{"qualified root", "rootCopy: root.|count", "count: 1"},
		{"qualified child", "childCopy: child.|count", "count: 2"},
		{"alias target", "outerCount: root.|count", "count: 1"},
		{"alias declaration", "aliasCopy: root.|outerCount", "outerCount: root"},
		{"unknown qualifier", "unknownCopy: other.|count", ""},
		{"binding does not use enclosing declaration", "    |count: 3", ""},
		{"binding in declaring object", "        |x: 4", "x;"},
		{"inline component ID scope", "innerCopy: root.|count", "count: 5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right, _ := strings.Cut(tc.use, "|")
			pos := posOf(t, doc, left+right, 0)
			pos.Character += len(left)
			locations, err := h.Definition(context.Background(), &lsp.DefinitionParams{
				TextDocumentPositionParams: lsp.TextDocumentPositionParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: uri},
					Position:     pos,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.decl == "" {
				if len(locations) != 0 {
					t.Fatalf("got %v, want no definition", locations)
				}
				return
			}
			start := posOf(t, doc, tc.decl, 0)
			end := start
			end.Character += strings.IndexAny(tc.decl, ":;")
			want := lsp.Location{URI: uri, Range: lsp.Range{Start: start, End: end}}
			if len(locations) != 1 || locations[0] != want {
				t.Fatalf("got %v, want %v", locations, want)
			}
		})
	}
}

func TestExtractIdFromBinding(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"id: root", "root"},
		{"id : foo", "foo"},
		{"width: 100", ""},
		{"no colon here", ""},
	}
	for _, tc := range cases {
		if got := extractIdFromBinding(tc.in); got != tc.want {
			t.Errorf("extractIdFromBinding(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
