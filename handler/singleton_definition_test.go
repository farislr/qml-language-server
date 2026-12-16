package handler

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/owenrumney/go-lsp/lsp"
)

// singletonTargetSource is the on-disk content of the singleton file.
const singletonTargetSource = `pragma Singleton

import QtQuick

SettingsData {
    property int batteryChargeLimit: 80
}
`

// rangeText returns the source text covered by an LSP range.
func rangeText(content string, r lsp.Range) string {
	lines := strings.Split(content, "\n")
	if r.Start.Line < 0 || r.Start.Line >= len(lines) {
		return ""
	}
	line := lines[r.Start.Line]
	start := r.Start.Character
	end := r.End.Character
	if r.End.Line != r.Start.Line || end > len(line) {
		end = len(line)
	}
	if start < 0 || start > len(line) {
		return ""
	}
	return line[start:end]
}

// lineOf returns the zero-based line of content containing needle.
func lineOf(t *testing.T, content, needle string) int {
	t.Helper()
	for i, l := range strings.Split(content, "\n") {
		if strings.Contains(l, needle) {
			return i
		}
	}
	t.Fatalf("needle %q not found in content", needle)
	return 0
}

// newSingletonFixture creates a temp shell workspace holding
// shell.qml and Common/SettingsData.qml, and returns the root plus the
// source and target file paths.
func newSingletonFixture(t *testing.T) (root, sourcePath, targetPath string) {
	t.Helper()
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "shell.qml"), []byte("ShellRoot {}\n"), 0o644); err != nil {
		t.Fatalf("write shell.qml: %v", err)
	}
	common := filepath.Join(root, "Common")
	if err := os.MkdirAll(common, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	sourcePath = filepath.Join(root, "BatteryTab.qml")
	if err := os.WriteFile(sourcePath, []byte(""), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	targetPath = filepath.Join(common, "SettingsData.qml")
	if err := os.WriteFile(targetPath, []byte(singletonTargetSource), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	return root, sourcePath, targetPath
}

// setupSingletonHandler opens the source document and, when targetText is
// non-empty, the singleton target document as well.
func setupSingletonHandler(t *testing.T, sourcePath, sourceText, targetText string) (*Handler, lsp.DocumentURI) {
	t.Helper()
	h := newTestHandler(t, lsp.DocumentURI(pathToURI(sourcePath)), sourceText)
	targetURI := lsp.DocumentURI(pathToURI(filepath.Join(filepath.Dir(sourcePath), "Common", "SettingsData.qml")))
	if targetText != "" {
		if err := h.DidOpen(context.Background(), &lsp.DidOpenTextDocumentParams{
			TextDocument: lsp.TextDocumentItem{URI: targetURI, Text: targetText},
		}); err != nil {
			t.Fatalf("DidOpen target: %v", err)
		}
	}
	return h, targetURI
}

// wordPos returns the position of the first character of word inside doc.
func wordPos(t *testing.T, doc, word string) lsp.Position {
	t.Helper()
	return posOf(t, doc, word, 0)
}

func TestDefinitionResolvesSingletonProperty(t *testing.T) {
	_, sourcePath, _ := newSingletonFixture(t)
	const source = `import QtQuick
import qs.Common

Item {
    property int limit: SettingsData.batteryChargeLimit
}
`
	h, targetURI := setupSingletonHandler(t, sourcePath, source, singletonTargetSource)

	for _, tc := range []struct {
		name string
		word string
		want string
	}{
		{"singleton word", "SettingsData", "SettingsData"},
		{"property word", "batteryChargeLimit", "batteryChargeLimit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
				TextDocumentPositionParams: lsp.TextDocumentPositionParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: lsp.DocumentURI(pathToURI(sourcePath))},
					Position:     wordPos(t, source, tc.word),
				},
			})
			if err != nil {
				t.Fatalf("Definition: %v", err)
			}
			if len(locs) != 1 {
				t.Fatalf("expected one location, got %d (%v)", len(locs), locs)
			}
			if locs[0].URI != targetURI {
				t.Errorf("URI = %q, want %q", locs[0].URI, targetURI)
			}
			got := rangeText(singletonTargetSource, locs[0].Range)
			if !strings.Contains(got, tc.want) {
				t.Errorf("range text = %q, want it to contain %q", got, tc.want)
			}
			if tc.want == "SettingsData" && strings.Contains(got, "batteryChargeLimit") {
				t.Errorf("singleton definition pointed at the property, want the root type name")
			}
		})
	}
}

func TestDefinitionResolvesAliasedSingletonImport(t *testing.T) {
	_, sourcePath, _ := newSingletonFixture(t)
	const source = `import QtQuick
import qs.Common as Common

Item {
    property int limit: Common.SettingsData.batteryChargeLimit
}
`
	h, targetURI := setupSingletonHandler(t, sourcePath, source, singletonTargetSource)

	for _, tc := range []struct {
		name string
		word string
		want string
	}{
		{"singleton word", "SettingsData", "SettingsData"},
		{"property word", "batteryChargeLimit", "batteryChargeLimit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
				TextDocumentPositionParams: lsp.TextDocumentPositionParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: lsp.DocumentURI(pathToURI(sourcePath))},
					Position:     wordPos(t, source, tc.word),
				},
			})
			if err != nil {
				t.Fatalf("Definition: %v", err)
			}
			if len(locs) != 1 {
				t.Fatalf("expected one location, got %d (%v)", len(locs), locs)
			}
			if locs[0].URI != targetURI {
				t.Errorf("URI = %q, want %q", locs[0].URI, targetURI)
			}
			if got := rangeText(singletonTargetSource, locs[0].Range); !strings.Contains(got, tc.want) {
				t.Errorf("range text = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

func TestDefinitionSingletonMissingCases(t *testing.T) {
	_, sourcePath, _ := newSingletonFixture(t)

	for _, tc := range []struct {
		name   string
		source string
		word   string
	}{
		{
			name: "missing property",
			source: `import QtQuick
import qs.Common

Item {
    property int limit: SettingsData.doesNotExist
}
`,
			word: "doesNotExist",
		},
		{
			name: "missing import",
			source: `import QtQuick

Item {
    property int limit: SettingsData.batteryChargeLimit
}
`,
			word: "batteryChargeLimit",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := setupSingletonHandler(t, sourcePath, tc.source, singletonTargetSource)
			locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
				TextDocumentPositionParams: lsp.TextDocumentPositionParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: lsp.DocumentURI(pathToURI(sourcePath))},
					Position:     wordPos(t, tc.source, tc.word),
				},
			})
			if err != nil {
				t.Fatalf("Definition: %v", err)
			}
			if len(locs) != 0 {
				t.Fatalf("expected no locations, got %d (%v)", len(locs), locs)
			}
		})
	}
}

func TestDefinitionSingletonPrefersOpenDocumentOverDisk(t *testing.T) {
	_, sourcePath, _ := newSingletonFixture(t)
	const source = `import QtQuick
import qs.Common

Item {
    property int limit: SettingsData.batteryChargeLimit
}
`
	// Unsaved edit: an extra property shifts the declaration down one line.
	const openTarget = `pragma Singleton

import QtQuick

SettingsData {
    property int unsavedExtra: 1
    property int batteryChargeLimit: 80
}
`

	h, targetURI := setupSingletonHandler(t, sourcePath, source, openTarget)

	locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
		TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: lsp.DocumentURI(pathToURI(sourcePath))},
			Position:     wordPos(t, source, "batteryChargeLimit"),
		},
	})
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 {
		t.Fatalf("expected one location, got %d (%v)", len(locs), locs)
	}
	if locs[0].URI != targetURI {
		t.Errorf("URI = %q, want %q", locs[0].URI, targetURI)
	}
	want := lineOf(t, openTarget, "batteryChargeLimit")
	if locs[0].Range.Start.Line != want {
		t.Errorf("definition line = %d, want %d (open document overlay)", locs[0].Range.Start.Line, want)
	}
}

func TestDefinitionSingletonRespectsJSShadowing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		needle string
		nth    int
		// wantSingleton reports whether the reference must still reach the
		// singleton file. A shadowed name must not jump across files.
		wantSingleton bool
	}{
		{
			name: "function parameter shadows",
			source: `import QtQuick
import qs.Common

Item {
    function use(SettingsData) {
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle: "SettingsData",
			nth:    1,
		},
		{
			name: "local const shadows",
			source: `import QtQuick
import qs.Common

Item {
    function use() {
        const SettingsData = 1
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle: "SettingsData",
			nth:    1,
		},
		{
			name: "sibling block does not shadow",
			source: `import QtQuick
import qs.Common

Item {
    function use() {
        if (true) {
            const SettingsData = 1
        }
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle:        "SettingsData",
			nth:           1,
			wantSingleton: true,
		},
		{
			name: "function scoped var in nested block shadows",
			source: `import QtQuick
import qs.Common

Item {
    function use() {
        if (true) {
            var SettingsData = 1
        }
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle: "SettingsData",
			nth:    1,
		},
		{
			name: "destructured parameter shadows",
			source: `import QtQuick
import qs.Common

Item {
    function use({ SettingsData }) {
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle: "SettingsData",
			nth:    1,
		},
		{
			name: "destructured local declaration shadows",
			source: `import QtQuick
import qs.Common

Item {
    function use(value) {
        const { SettingsData } = value
        return SettingsData.batteryChargeLimit
    }
}
`,
			needle: "SettingsData",
			nth:    1,
		},
		{
			name: "alias shadow blocks qualified access",
			source: `import QtQuick
import qs.Common as Common

Item {
    function use() {
        const Common = 1
        return Common.SettingsData.batteryChargeLimit
    }
}
`,
			needle: "Common.SettingsData",
			nth:    0,
		},
		{
			name: "computed method name is outside parameter scope",
			source: `import QtQuick
import qs.Common

Item {
    property var methods: ({ [SettingsData.batteryChargeLimit](SettingsData) {} })
}
`,
			needle:        "batteryChargeLimit",
			wantSingleton: true,
		},
		{
			name: "unshadowed reference still jumps",
			source: `import QtQuick
import qs.Common

Item {
    property int limit: SettingsData.batteryChargeLimit
}
`,
			needle:        "SettingsData",
			nth:           0,
			wantSingleton: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sourcePath, _ := newSingletonFixture(t)
			h, targetURI := setupSingletonHandler(t, sourcePath, tc.source, singletonTargetSource)

			locs, err := h.Definition(context.Background(), &lsp.DefinitionParams{
				TextDocumentPositionParams: lsp.TextDocumentPositionParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: lsp.DocumentURI(pathToURI(sourcePath))},
					Position:     posOf(t, tc.source, tc.needle, tc.nth),
				},
			})
			if err != nil {
				t.Fatalf("Definition: %v", err)
			}
			for _, loc := range locs {
				if loc.URI == targetURI {
					if !tc.wantSingleton {
						t.Errorf("shadowed name jumped to the singleton file at %v", loc.Range)
					}
					return
				}
			}
			if tc.wantSingleton {
				t.Fatalf("expected a location in %q, got %v", targetURI, locs)
			}
		})
	}
}
