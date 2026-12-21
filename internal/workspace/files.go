// Package workspace reads the folder the agent works in: its files, a text
// search over them, and what Git says about them.
package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Entry is one row of the file tree.
type Entry struct {
	Name   string
	Path   string
	Dir    bool
	Size   int64
	Hidden bool
	Link   bool
}

// ReadDir lists a folder: subfolders first, then files, each by name, the
// way an editor's tree does.
func ReadDir(dir string) ([]Entry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		name := it.Name()
		if name == ".DS_Store" {
			continue
		}
		info, ierr := it.Info()
		e := Entry{
			Name:   name,
			Path:   filepath.Join(dir, name),
			Dir:    it.IsDir(),
			Hidden: strings.HasPrefix(name, "."),
			Link:   info != nil && ierr == nil && info.Mode()&os.ModeSymlink != 0,
		}
		if info != nil && ierr == nil {
			e.Size = info.Size()
			if e.Link {
				// Follow the link to see whether it points at a folder.
				if st, err := os.Stat(e.Path); err == nil {
					e.Dir = st.IsDir()
				}
			}
		}
		if e.Dir && name == ".git" {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Root returns the folder to show for a working directory: the top of its
// Git repository when it has one, else the folder itself.
func Root(dir string) string {
	for d := dir; d != "" && d != "/"; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return dir
}

// Rel is path as it reads from root, for showing in a tree or a mention.
func Rel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return rel
}

// Trash moves a path to the user's Trash, so a delete from the tree is one
// the Finder can undo. A workspace on another volume cannot be renamed into
// the Trash, so it is copied there and the original dropped, which is what
// the Finder does too.
func Trash(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(dir, filepath.Base(path))
	stamp := time.Now().Format("20060102-150405.000000000")
	for index := 1; ; index++ {
		_, err := os.Lstat(dest)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return err
		}
		dest = filepath.Join(dir, filepath.Base(path)+" "+stamp+" "+strconv.Itoa(index))
	}
	if err := os.Rename(path, dest); err == nil {
		return nil
	}
	if err := copyPath(path, dest); err != nil {
		// A half-copied folder in the Trash is worse than nothing: drop it
		// and keep the original where it was.
		_ = os.RemoveAll(dest)
		return err
	}
	return os.RemoveAll(path)
}

// Paste puts src into dir under its own name, refusing to replace what is
// already there; a cut moves it instead of copying it. It returns the new
// path.
func Paste(src, dir string, cut bool) (string, error) {
	dest := filepath.Join(dir, filepath.Base(src))
	if dir == src || insidePath(src, dir) {
		return "", fmt.Errorf("不能把 %s 放进它自己里面", filepath.Base(src))
	}
	if _, err := os.Lstat(dest); err == nil {
		return "", fmt.Errorf("%s 已经存在", filepath.Base(dest))
	}
	if cut {
		if err := os.Rename(src, dest); err == nil {
			return dest, nil
		}
		if err := copyPath(src, dest); err != nil {
			_ = os.RemoveAll(dest)
			return "", err
		}
		return dest, os.RemoveAll(src)
	}
	if err := copyPath(src, dest); err != nil {
		_ = os.RemoveAll(dest)
		return "", err
	}
	return dest, nil
}

// Import copies a file or folder from another app into dir, under a name
// that is free: a second one of the same name is "name 2", the way a
// Finder drop lands beside what is already there. Importing a folder into
// itself does nothing.
func Import(src, dir string) (string, error) {
	if _, err := os.Lstat(src); err != nil {
		return "", err
	}
	if insidePath(src, dir) || filepath.Dir(src) == dir {
		return src, nil
	}
	name, ext := splitExt(filepath.Base(src))
	for i := 1; ; i++ {
		cand := name
		if i > 1 {
			cand = name + " " + strconv.Itoa(i)
		}
		dest := filepath.Join(dir, cand+ext)
		if _, err := os.Lstat(dest); err != nil {
			if err := copyPath(src, dest); err != nil {
				// A half-copied folder is worse than nothing.
				_ = os.RemoveAll(dest)
				return "", err
			}
			return dest, nil
		}
	}
}

// splitExt cuts a name into its stem and its extension, so " 2" lands
// between them: "report 2.md", not "report.md 2".
func splitExt(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	return strings.TrimSuffix(name, ext), ext
}

// insidePath reports whether path sits under parent.
func insidePath(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// copyPath duplicates a file, a folder or a link, keeping its mode.
func copyPath(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	case info.IsDir():
		if err := os.MkdirAll(to, info.Mode().Perm()); err != nil {
			return err
		}
		items, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := copyPath(filepath.Join(from, it.Name()), filepath.Join(to, it.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	}
}
