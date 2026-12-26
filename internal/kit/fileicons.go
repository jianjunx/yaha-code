package kit

import (
	"embed"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed treeicons/symbol-icon-theme.json treeicons/icons
var treeIconFS embed.FS

type symbolTheme struct {
	File, Folder                           string
	IconDefinitions                        map[string]struct{ IconPath string }
	FileNames, FileExtensions, FolderNames map[string]string
}

var symbols = sync.OnceValue(func() *symbolTheme {
	data, err := treeIconFS.ReadFile("treeicons/symbol-icon-theme.json")
	if err != nil {
		panic(err)
	}
	var t symbolTheme
	if err := json.Unmarshal(data, &t); err != nil {
		panic(err)
	}
	for _, names := range []map[string]string{t.FileNames, t.FileExtensions, t.FolderNames} {
		for name, id := range names {
			names[strings.ToLower(name)] = id
		}
	}
	return &t
})

var treeCache sync.Map

// Symbols uses the same artwork for both appearances. Decode only visible icons.
func treeIcon(id string) *ui.SVG {
	path := strings.TrimPrefix(symbols().IconDefinitions[id].IconPath, "./")
	if glyph, ok := treeCache.Load(path); ok {
		return glyph.(*ui.SVG)
	}
	data, err := treeIconFS.ReadFile("treeicons/" + path)
	if err != nil {
		panic(err)
	}
	glyph := ui.MustParseSVG(data)
	treeCache.Store(path, glyph)
	return glyph
}

func FolderGlyph(name string) *ui.SVG {
	t := symbols()
	if id := t.FolderNames[strings.ToLower(name)]; id != "" {
		return treeIcon(id)
	}
	return treeIcon(t.Folder)
}

func FileGlyph(name string) *ui.SVG { return treeIcon(fileIconName(name)) }

func fileIconName(name string) string {
	t := symbols()
	base := strings.ToLower(filepath.Base(name))
	if id := t.FileNames[base]; id != "" {
		return id
	}
	// Match compound extensions such as test.ts and d.ts before ts.
	for {
		_, suffix, ok := strings.Cut(base, ".")
		if !ok {
			return t.File
		}
		if id := t.FileExtensions[suffix]; id != "" {
			return id
		}
		base = suffix
	}
}
