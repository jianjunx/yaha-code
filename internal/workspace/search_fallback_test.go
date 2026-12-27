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

func TestSearchBufferReplacesOnlyMatchingFile(t *testing.T) {
	base := Result{Query: "item[0-9]", Files: 3, Hits: []Hit{
		{Path: "a.go", Line: 1, Text: "item1"},
		{Path: "b.go", Line: 1, Text: "item2"},
		{Path: "b.go", Line: 2, Text: "item3"},
		{Path: "c.go", Line: 3, Text: "item4"},
	}}
	opts := SearchOptions{Regex: true, WholeWord: true, CaseSensitive: true, Include: "*.go", Exclude: "tmp/**"}
	got := base.WithBuffer("b.go", "ITEM1\r\nitem23\r\nitem5\r\n", opts, 500)
	if got.Files != 3 || len(got.Hits) != 3 || got.Hits[1] != (Hit{Path: "b.go", Line: 3, Text: "item5"}) || got.Hits[2].Path != "c.go" {
		t.Fatalf("wrong replacement: %+v", got)
	}
	if len(base.Hits) != 4 || base.Hits[1].Text != "item2" || base.Hits[2].Text != "item3" {
		t.Fatalf("original hits mutated: %+v", base.Hits)
	}
	got = got.WithBuffer("b.go", "", opts, 500)
	if got.Files != 2 || len(got.Hits) != 2 {
		t.Fatal(got)
	}
	for _, rel := range []string{"test.txt", "tmp/test.go", "vendor/lib/test.go", "../outside.go"} {
		if r := got.WithBuffer(rel, "item1", opts, 500); len(r.Hits) != 2 {
			t.Errorf("included %s: %+v", rel, r)
		}
	}
	got = got.WithBuffer("a.go", "item7\nitem8", opts, 2)
	if got.Files != 1 || !got.Truncated || len(got.Hits) != 2 {
		t.Fatal(got)
	}
}
