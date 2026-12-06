package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSnapshotToolCompletionFollowsStatus(t *testing.T) {
	for _, kind := range []ItemKind{KindCommand, KindFileChange, KindMCPTool, KindDynamicTool, KindCollabTool} {
		for _, status := range []string{"inProgress", "pending", "completed", "failed", "declined", "interrupted"} {
			t.Run(string(kind)+"/"+status, func(t *testing.T) {
				it := ParseItem(json.RawMessage(fmt.Sprintf(`{"id":"item","type":%q,"status":%q}`, kind, status)))
				want := status != "inProgress" && status != "pending"
				if it == nil || it.Complete != want {
					t.Fatalf("wrong completion: %+v", it)
				}
			})
		}
	}
	if it := ParseItem(json.RawMessage(`{"id":"reply","type":"agentMessage","text":"saved"}`)); !it.Complete {
		t.Fatal("saved messages must remain complete")
	}
}

// TestStreamedTextGrowsLinearly checks that a streamed field is the
// concatenation of its deltas, that a snapshot replacing it starts the next
// delta over from the new text, and that the buffers do not keep a copy per
// delta: growing 20000 bytes in 1-byte deltas must not allocate per byte.
func TestStreamedTextGrowsLinearly(t *testing.T) {
	it := &Item{Kind: KindAgentMessage}
	var want strings.Builder
	for i := range 200 {
		delta := fmt.Sprintf("%03d", i)
		it.AppendDelta("agent", delta, 0)
		it.AppendDelta("output", delta, 0)
		want.WriteString(delta)
	}
	if it.Text != want.String() || it.Output != want.String() {
		t.Fatalf("streamed text = %q, want %q", it.Text, want.String())
	}

	// A finished snapshot replaces both fields; the next delta continues
	// from it rather than from what the buffer grew before.
	it.Text, it.Output = "final:", "final:"
	it.ResetStream()
	it.AppendDelta("agent", "more", 0)
	it.AppendDelta("output", "more", 0)
	if it.Text != "final:more" || it.Output != "final:more" {
		t.Fatalf("after snapshot = %q / %q", it.Text, it.Output)
	}

	// Reasoning summaries and details grow the same way, per index.
	it = &Item{Kind: KindReasoning}
	it.AppendDelta("reasoning", "one", 1)
	it.AppendDelta("reasoningText", "two", 0)
	it.AppendDelta("reasoning", "!", 1)
	if fmt.Sprint(it.Summary) != "[ one!]" || fmt.Sprint(it.Detail) != "[two]" {
		t.Fatalf("summary = %v, detail = %v", it.Summary, it.Detail)
	}

	// One byte at a time, the field's bytes are built once, not per delta:
	// a quadratic concatenation would allocate the square of the length.
	it = &Item{Kind: KindAgentMessage}
	delta := strings.Repeat("x", 20000)
	allocs := testing.AllocsPerRun(3, func() {
		it.Text, it.Output = "", ""
		it.ResetStream()
		for range 200 {
			it.AppendDelta("output", delta, 0)
		}
	})
	// The buffer grows, but only geometrically: far fewer allocations than
	// the 200 deltas, and none for the text itself.
	if allocs > 40 {
		t.Fatalf("2000 deltas took %v allocations", allocs)
	}
	if len(it.Output) != 200*len(delta) {
		t.Fatalf("output length = %d", len(it.Output))
	}
}

// TestStreamReseedKeepsHandedOutText covers the field set from outside
// without ResetStream: the next delta starts the buffer over from what the
// field says, and the text the buffer handed out before keeps its own, as
// a frame's view still reads it. Reset drops the buffer's array, so
// starting over writes a new one; this holds that, and would catch a reset
// changed to reuse the bytes in place.
func TestStreamReseedKeepsHandedOutText(t *testing.T) {
	it := &Item{Kind: KindAgentMessage}
	it.AppendDelta("agent", "one", 0)
	shown := it.Text
	it.Text = "x"
	it.AppendDelta("agent", "!", 0)
	if it.Text != "x!" {
		t.Fatalf("text after the snapshot = %q, want %q", it.Text, "x!")
	}
	if shown != "one" {
		t.Fatalf("text handed out before the snapshot became %q, want %q", shown, "one")
	}
}
