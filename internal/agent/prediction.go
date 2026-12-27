package agent

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/deepseek"
	"my-codex/internal/design"
)

// Only the visible turn can own a prediction. The preview never enters the
// text buffer, undo history or persisted draft until the user accepts it.
type promptPrediction struct {
	session    *Session
	kind       agentapi.Kind
	turn, text string
	cancel     context.CancelFunc
}

func (a *App) canPredict(session *Session) bool {
	if session == nil || a.current != session || a.page != PageChat || session.Active || session.Loading || session.WriterBusy ||
		a.draft != "" || len(a.attachments) > 0 || a.pickerOpen || a.approvalFor(session.Info.ID) != nil {
		return false
	}
	if t := a.activeTab(); t != nil && (t.Kind != TabThread || t.S != session) {
		return false
	}
	if st := a.composition.editor; st != nil {
		if _, _, marked := st.MarkedRange(); marked || st.Buffer.Len() != 0 {
			return false
		}
	}
	return true
}

func (a *App) dismissPrediction() {
	if p := a.prediction; p != nil {
		p.cancel()
		a.prediction = nil
		if p.text != "" {
			a.live.prediction.refresh()
		}
	}
}

func (a *App) predictNext(session *Session, turn string) {
	if !a.canPredict(session) {
		return
	}
	cli := a.backendForSession(session)
	if cli == nil || !a.preferences[cli.Kind()].SuggestionsEnabled(cli.Kind()) {
		return
	}
	a.dismissPrediction()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	p := &promptPrediction{session: session, kind: cli.Kind(), turn: turn, cancel: cancel}
	a.prediction = p
	// Some turns yield no notification. Stop waiting even when the RPC
	// itself succeeded, and leave an already visible suggestion alone.
	stopWaiting := func() {
		a.post(func() {
			if a.prediction == p && p.text == "" {
				a.dismissPrediction()
			}
		})
	}
	context.AfterFunc(ctx, func() {
		if ctx.Err() == context.DeadlineExceeded {
			stopWaiting()
		}
	})
	thread := session.Info.ID
	switch p.kind {
	case agentapi.KindClaude:
		// Claude prints a prompt_suggestion after result, when one is available.
		return
	case agentapi.KindCodex:
		client, ok := cli.(interface {
			RequestPrediction(context.Context, string, string) error
		})
		if !ok {
			a.dismissPrediction()
			return
		}
		go func() {
			if err := client.RequestPrediction(ctx, thread, turn); err != nil {
				stopWaiting()
			}
		}()
	case agentapi.KindDeepSeek:
		client, ok := cli.(*deepseek.Client)
		input := predictionInput(session, turn)
		if !ok || input == nil {
			a.dismissPrediction()
			return
		}
		go func() {
			text := client.Predict(ctx, thread, *input)
			a.post(func() { a.showPrediction(p, text) })
		}()
	default:
		a.dismissPrediction()
	}
}

func (a *App) predictionUpdated(data json.RawMessage) {
	var ev struct {
		ThreadID, SourceTurnID string
		Result                 struct{ Type, Text string }
	}
	p := a.prediction
	if p == nil || p.kind == agentapi.KindDeepSeek || json.Unmarshal(data, &ev) != nil || ev.ThreadID != p.session.Info.ID || ev.SourceTurnID != p.turn {
		return
	}
	if ev.Result.Type != "completed" {
		a.dismissPrediction()
		return
	}
	a.showPrediction(p, ev.Result.Text)
}

func (a *App) showPrediction(p *promptPrediction, text string) {
	if p != a.prediction || p.text != "" {
		return
	}
	text = strings.TrimSpace(text)
	if !a.canPredict(p.session) || !a.preferences[p.kind].SuggestionsEnabled(p.kind) || text == "" ||
		utf8.RuneCountInString(text) > 160 || strings.IndexFunc(text, unicode.IsControl) >= 0 || len(composerChips(text)) != 0 {
		a.dismissPrediction()
		return
	}
	p.cancel()
	p.text = text
	a.live.prediction.refresh()
}

func (a *App) predictionKey(key ui.Key, mods ui.Modifiers) bool {
	p := a.prediction
	if p == nil || mods != 0 || (key != ui.KeyTab && key != ui.KeyEscape) || !a.canPredict(p.session) {
		return false
	}
	if key == ui.KeyTab && p.text == "" {
		return false
	}
	a.dismissPrediction()
	if key == ui.KeyTab {
		a.composition.editor.Insert(p.text)
	}
	return true
}

func (a *App) predictionPreview() {
	st := a.composition.editor
	p := a.prediction
	if p == nil || p.text == "" {
		if st.Placeholder == "" {
			st.Placeholder = composerPlaceholder
			st.Refresh()
		}
		return
	}
	st.Placeholder = ""
	st.Refresh()
	ui.Row().Key(p.turn).PassThrough(true).Style(s.Position(s.Absolute), s.Top(12), s.Left(20), s.Right(12),
		s.Height(st.Font.Size*st.LineHeight), s.Align(s.Center), s.Gap(8),
		ui.Animate(&ui.Transition{Animation: design.EaseOut}), s.Enter(s.Opacity(0))).Children(func() {
		ui.Text(p.text).Style(s.Font(design.Sans), s.FontSize(st.Font.Size), s.TextColor(design.Muted), s.SingleLine(true))
		ui.Text("Tab").Style(s.NoShrink(true), s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.BorderWidth(1), s.BorderColor(design.LineStrong), s.Radius(4), s.Padding(1, 5, 1, 5))
	})
}

// Harness does not echo the user item over ACP, so it may still have the
// optimistic local ID. Never walk into a previous turn or include tool output.
func predictionInput(session *Session, turn string) *deepseek.PredictionInput {
	input := deepseek.PredictionInput{Model: session.sessionChoice.Model}
	if input.Model == "" {
		return nil
	}
	for i := len(session.Items) - 1; i >= 0; i-- {
		item := session.Items[i]
		if item.Kind == codex.KindUserMessage {
			local := item.TurnID == "" && strings.HasPrefix(item.ID, "local-")
			if !local && item.TurnID != turn || len(item.Replies) > 0 || strings.HasPrefix(item.Text, asyncReplyStart) {
				return nil
			}
			input.User = strings.TrimSpace(item.Text)
			break
		}
		if item.TurnID != turn {
			break
		}
		if input.Reply == "" && item.Kind == codex.KindAgentMessage && len(item.AsyncQuestions) == 0 {
			input.Reply = strings.TrimSpace(item.Text)
		}
	}
	if input.User == "" || input.Reply == "" {
		return nil
	}
	if r := []rune(input.User); len(r) > 500 {
		input.User = string(r[:500])
	}
	if r := []rune(input.Reply); len(r) > 1200 {
		input.Reply = string(r[len(r)-1200:])
	}
	return &input
}
