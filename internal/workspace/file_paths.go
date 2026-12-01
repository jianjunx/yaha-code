package workspace

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// FilePaths includes hidden and ignored files for explicit user references.
func FilePaths(ctx context.Context, root string) ([]string, error) {
	if rg, err := exec.LookPath("rg"); err == nil {
		cmd := exec.CommandContext(ctx, rg, "--files", "--hidden", "--no-ignore", "--null", "--glob", "!.git", "--", ".")
		cmd.Dir = root
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
			err = nil
		}
		var paths []string
		for _, path := range bytes.Split(out, []byte{0}) {
			if len(path) > 0 {
				paths = append(paths, strings.TrimPrefix(string(path), "./"))
			}
		}
		slices.Sort(paths)
		return paths, err
	}
	return walkFilePaths(ctx, root)
}

func walkFilePaths(ctx context.Context, root string) ([]string, error) {
	var paths []string
	var readErr error
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == root {
				return err
			}
			readErr = errors.Join(readErr, err)
			return nil
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, relative)
		return nil
	})
	return paths, errors.Join(err, readErr)
}
