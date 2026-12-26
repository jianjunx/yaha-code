package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSymbolsAssets(t *testing.T) {
	theme := symbols()
	for id, def := range theme.IconDefinitions {
		data, err := treeIconFS.ReadFile("treeicons/" + strings.TrimPrefix(def.IconPath, "./"))
		if err != nil {
			t.Error(err)
			continue
		}
		if _, err := ui.ParseSVG(data); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, names := range []map[string]string{theme.FileNames, theme.FileExtensions, theme.FolderNames} {
		for name, id := range names {
			if _, ok := theme.IconDefinitions[id]; !ok {
				t.Errorf("%s: missing icon %s", name, id)
			}
		}
	}
}

func TestFileIcons(t *testing.T) {
	for file, want := range map[string]string{"src/main.test.go": "go", "Widget.TSX": "react-ts", "api.test.ts": "ts-test", "types.d.ts": "ts-types", "go.mod": "go-mod", ".env.local": "gear", "mygo.json": "brackets-yellow", "README.md": "readme", "notes.unknown": "document"} {
		if got := fileIconName(file); got != want {
			t.Errorf("%s: got %s, want %s", file, got, want)
		}
	}
	if FolderGlyph("DOCS") != treeIcon("folder-documents") || FolderGlyph("unknown-folder") != treeIcon("folder") {
		t.Fatal("incorrect folder mapping")
	}
}
