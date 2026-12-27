package agent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

type commitPrompt struct {
	thread, text string
	opts         codex.TurnOptions
}

type commitEngine struct {
	stubEngine
	sent chan commitPrompt
}

func (c commitEngine) StartTurn(_ context.Context, thread, text string, opts codex.TurnOptions) (string, error) {
	c.sent <- commitPrompt{thread, text, opts}
	return "next", nil
}

func newCommitChat(t *testing.T, kind agentapi.Kind) (*App, *ui.Tester, chan commitPrompt) {
	t.Helper()
	a := New()
	a.cwd = t.TempDir()
	a.collapsed, a.panel, a.page, a.conn = true, PanelNone, PageChat, ConnReady
	cli := commitEngine{stubEngine{kind}, make(chan commitPrompt, 2)}
	a.backends = map[agentapi.Kind]agentapi.Backend{kind: cli}
	a.agent, a.cli = kind, cli
	a.current = a.ensureSession(codex.SessionInfo{ID: "thread", CWD: a.cwd, Agent: string(kind)})
	a.current.Items = []*codex.Item{
		{ID: "test", TurnID: "turn", Kind: codex.KindCommand, Command: "go test ./...", Complete: true},
		{ID: "done", TurnID: "turn", Kind: codex.KindAgentMessage, Text: "已完成修改，所有测试通过。", Complete: true},
	}
	a.current.finishTurn("turn", "completed", 205*time.Second)
	a.gitWorkdir = a.cwd
	a.git = workspace.Status{Root: a.cwd, Repo: true, Branch: "feature/v0.2.1", Changed: []workspace.Change{{Path: "main.go"}}, Staged: []workspace.Change{{Path: "main.go"}}, Untracked: []workspace.Change{{Path: "main_test.go"}}}
	a.markChanges()
	tt := ui.NewTesterWith(a.mount(a.chat), 720, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Frame()
	return a, tt, cli.sent
}

func TestChatCommitShortcuts(t *testing.T) {
	for _, kind := range engineKinds {
		for _, tc := range []struct{ label, prompt string }{
			{"提交", "提交本次对话相关的改动，不要推送。"},
			{"提交&推送", "提交本次对话相关的改动，并推送当前分支。"},
		} {
			t.Run(string(kind)+tc.label, func(t *testing.T) {
				a, tt, sent := newCommitChat(t, kind)
				if !tt.HasText("·") || tt.HasText("2 个文件有改动") {
					t.Fatal(tt.Texts())
				}
				if err := tt.Focus("描述你要做的事"); err != nil {
					t.Fatal(err)
				}
				tt.Type("稍后发送的草稿")
				a.attachments = []Attachment{{Path: "local.png", Image: true}}
				a.refresh()
				tt.Frame()
				if err := tt.Click(tc.label); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Frame()
				select {
				case msg := <-sent:
					if msg.thread != "thread" || msg.text != tc.prompt || len(msg.opts.Images) != 0 || len(msg.opts.References) != 0 || msg.opts.Approval != a.approvalPolicy {
						t.Fatalf("%+v", msg)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("shortcut did not send a message")
				}
				a.requestCommit(a.current, tc.prompt)
				if len(a.current.Items) != 3 || a.current.Items[2].Text != tc.prompt || a.current.thinking["turn:turn"] || !a.current.Active || tt.HasText("提交&推送") {
					t.Fatal(tt.Texts())
				}
				if a.draft != "稍后发送的草稿" || a.composition.editor.Buffer.String() != a.draft || len(a.attachments) != 1 {
					t.Fatal("lost draft or attachment")
				}
			})
		}
	}
}

func TestChatCommitActionsVisibility(t *testing.T) {
	a, tt, _ := newCommitChat(t, agentapi.KindCodex)
	for _, width := range []int{720, 360} {
		tt.Resize(float32(width), 400)
		tt.Frame()
		head, hasHead := tt.Find("用时 3分25秒")
		commit, ok := tt.Find("提交")
		dot, hasDot := tt.Find("·")
		push, ok2 := tt.Find("提交&推送")
		if !hasHead || !ok || !hasDot || !ok2 || head.X+head.W > commit.X || commit.X+commit.W > dot.X || dot.X+dot.W > push.X || push.X+push.W > float32(width) || commit.Y != head.Y || push.Y != head.Y {
			t.Fatalf("head=%+v commit=%+v dot=%+v push=%+v", head, commit, dot, push)
		}
		if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
			name := "chat-commit.png"
			if width == 360 {
				name = "chat-commit-narrow.png"
			}
			writeActivityShot(t, tt, dir, name)
		}
	}
	for _, open := range []bool{true, false} {
		if err := tt.Click("用时 3分25秒"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.current.thinking["turn:turn"] != open || !tt.HasText("提交&推送") || a.current.Active {
			t.Fatal(tt.Texts())
		}
	}
	if err := tt.Focus("描述你要做的事"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("zhong", 5)
	check := func(want bool) {
		t.Helper()
		a.live.turn.refresh()
		a.live.git.refresh()
		tt.Frame()
		if tt.HasText("提交&推送") != want || tt.HasText("提交") != want || tt.HasText("·") != want {
			t.Fatal(tt.Texts())
		}
		if _, _, ok := a.composition.editor.MarkedRange(); !ok {
			t.Fatal("composer lost marked text")
		}
	}
	saved := a.git
	a.git = workspace.Status{Repo: true}
	check(false)
	a.git = saved
	check(true)
	a.current.Active = true
	check(false)
	a.current.Active = false
	a.gitCheckoutBusy = true
	check(false)
	a.gitCheckoutBusy = false
	a.approvals = []*Approval{{ThreadID: "thread", Kind: "command", Title: "等待批准", Decisions: []string{"accept", "cancel"}}}
	check(false)
	a.approvals = nil
	a.current.Loading = true
	check(false)
	a.current.Loading = false
	a.current.WriterBusy = true
	check(false)
	a.current.WriterBusy = false
	a.current.Info.CWD = t.TempDir()
	check(false)
	a.current.Info.CWD = a.cwd
	check(true)
	a.gitWorkdir = "other"
	check(false)
}

func TestChatCommitActionsFollowLatestTurn(t *testing.T) {
	a, tt, _ := newCommitChat(t, agentapi.KindCodex)
	s := a.current
	s.Items = append(s.Items,
		&codex.Item{ID: "test2", TurnID: "next", Kind: codex.KindCommand, Command: "git diff", Complete: true},
		&codex.Item{ID: "done2", TurnID: "next", Kind: codex.KindAgentMessage, Text: "检查完毕。", Complete: true})
	s.finishTurn("next", "completed", 9*time.Second)
	a.live.refreshTurn()
	tt.Frame()
	prev, ok := tt.Find("用时 3分25秒")
	last, ok2 := tt.Find("用时 9秒")
	btn, ok3 := tt.Find("提交&推送")
	if !ok || !ok2 || !ok3 || prev.Y >= last.Y || last.Y != btn.Y {
		t.Fatalf("previous=%v, latest=%v, action=%v, %v", prev, last, btn, tt.Texts())
	}
	count := 0
	for _, text := range tt.Texts() {
		if text == "·" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("repeated actions: %v", tt.Texts())
	}
	a.git = workspace.Status{Repo: true}
	a.live.git.refresh()
	tt.Frame()
	if tt.HasText("提交&推送") || !tt.HasText("用时 9秒") {
		t.Fatal(tt.Texts())
	}
}
