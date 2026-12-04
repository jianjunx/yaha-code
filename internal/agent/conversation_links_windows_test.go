package agent

import "testing"

func TestWindowsConversationFilePaths(t *testing.T) {
	for _, path := range []string{`C:\work\设计 notes #100%.md`, `\\server\share\notes.md`} {
		ref := fileChipText(path)
		chips := composerChips(ref)
		if len(chips) != 1 || chips[0].target != path {
			t.Fatalf("composer parsed %q as %+v", ref, chips)
		}
		destination := ref[1 : len(ref)-1]
		if got, line := conversationFile("", destination+"#L8"); got != path || line != 8 {
			t.Fatalf("file URL opened %q at line %d", got, line)
		}
	}
	if path, line := conversationFile("", "C:/work/notes.md:12:3"); path != `C:\work\notes.md` || line != 12 {
		t.Fatalf("raw drive path opened %q at line %d", path, line)
	}
}
