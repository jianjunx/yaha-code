package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSearchFilesFallback(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("prefixed\r\nPrefix\r\nprefix\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result := searchFiles(context.Background(), root, Result{Query: "prefix"}, SearchOptions{WholeWord: true}, compileFilter([]string{"*.txt"}, nil), 1, time.Now())
	if result.Err != "" || result.Files != 1 || len(result.Hits) != 1 || !result.Truncated || result.Hits[0] != (Hit{Path: "notes.txt", Line: 2, Text: "Prefix"}) {
		t.Fatalf("unexpected search result: %+v", result)
	}
}
