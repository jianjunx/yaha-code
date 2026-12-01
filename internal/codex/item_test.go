package codex

import (
	"encoding/json"
	"fmt"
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
