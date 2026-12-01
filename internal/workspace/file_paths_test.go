package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFilePathsIncludesHiddenAndIgnored(t *testing.T) {
	root := t.TempDir()
	files := []string{".gitignore", ".codex/hooks.json", ".env.local", "ignored/generated.go", "node_modules/package/index.js", "src/有空格 文件.go", "src/main.go"}
	for _, file := range append(slices.Clone(files), ".git/objects/internal") {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		content := "contents"
		if file == ".gitignore" {
			content = "ignored/\nnode_modules/\n.env*\n"
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(files)
	for _, scan := range []func(context.Context, string) ([]string, error){FilePaths, walkFilePaths} {
		got, err := scan(context.Background(), root)
		if err != nil || !slices.Equal(got, files) {
			t.Fatalf("files = %v, err = %v; want %v", got, err, files)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := scan(ctx, root); err == nil {
			t.Fatal("cancelled scan succeeded")
		}
		if _, err := scan(context.Background(), filepath.Join(root, "missing")); err == nil {
			t.Fatal("missing root reported as an empty project")
		}
	}
}
