package kit

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The tree's marks come from Material Icon Theme: the drawings carry their
// own colors, so a folder keeps its hue in both palettes and only the page
// around it changes. treeicons_gen.go holds the name tables.

var (
	treeMu    sync.Mutex
	treeCache = map[string]*ui.SVG{}
)

// treeIcon parses a bundled drawing once and shares it across rows.
func treeIcon(name string) *ui.SVG {
	treeMu.Lock()
	s, ok := treeCache[name]
	treeMu.Unlock()
	if ok {
		return s
	}
	data, err := treeIconFS.ReadFile("treeicons/" + name + ".svg")
	if err != nil {
		if name == fileIconDefault {
			return nil
		}
		return treeIcon(fileIconDefault)
	}
	s = ui.MustParseSVG(data)
	treeMu.Lock()
	treeCache[name] = s
	treeMu.Unlock()
	return s
}

// FolderGlyph is a folder's mark. Its name picks the color and the drawing:
// agents get a robot, docs a page, and so on, as an editor's icon theme does.
// An open folder keeps the same mark; its chevron already says it is open.
func FolderGlyph(name string, open bool) *ui.SVG {
	key := strings.ToLower(name)
	icon, ok := folderIconByName[key]
	if !ok {
		icon, ok = folderIconByName[strings.TrimPrefix(key, ".")]
	}
	if !ok {
		icon = folderIconDefault
	}
	return treeIcon(icon)
}

// FileGlyph is a file's mark, picked by its whole name first and then by
// its extension.
func FileGlyph(name string) *ui.SVG {
	base := strings.ToLower(filepath.Base(name))
	if icon, ok := fileIconByName[base]; ok {
		return treeIcon(icon)
	}
	if i := strings.IndexByte(base, '.'); i > 0 {
		// "app.test.go" and "app.go" are both Go files.
		if icon, ok := fileIconByName[base[:i]]; ok {
			return treeIcon(icon)
		}
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(base)), ".")
	if icon, ok := fileIconByExt[ext]; ok {
		return treeIcon(icon)
	}
	return treeIcon(fileIconDefault)
}
