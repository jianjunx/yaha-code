package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"my-codex/internal/codex"
)

const asyncReplyStart = "<send_user_message_question_reply>"
const asyncReplyEnd = "</send_user_message_question_reply>"

type asyncReply struct {
	ID       string `json:"questionItemId"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func parseAsyncReply(text string) []asyncReply {
	body, ok := strings.CutPrefix(strings.TrimSpace(text), asyncReplyStart)
	if !ok {
		return nil
	}
	body, ok = strings.CutSuffix(body, asyncReplyEnd)
	if !ok {
		return nil
	}
	var replies []asyncReply
	if json.Unmarshal([]byte(body), &replies) != nil {
		var single asyncReply
		if json.Unmarshal([]byte(body), &single) != nil {
			return nil
		}
		replies = []asyncReply{single}
	}
	for _, reply := range replies {
		if reply.ID == "" || reply.Answer == "" {
			return nil
		}
	}
	return replies
}

func (a *App) queueAsyncForm(s *Session, it *codex.Item) {
	if len(it.AsyncQuestions) == 0 || it.ID == "" || s.answeredForms[it.ID] {
		return
	}
	for _, pending := range a.approvals {
		if pending.ThreadID == s.Info.ID && pending.AsyncItem == it.ID {
			return
		}
	}
	a.reqSeq++
	ap := &Approval{ReqID: -int64(a.reqSeq), ThreadID: s.Info.ID, AsyncItem: it.ID,
		Kind: "userInput", Title: "需要你的回答"}
	for i, form := range it.AsyncQuestions {
		id, _ := json.Marshal([]any{"request_user_input_async", it.ID, i})
		q := InputQuestion{ID: string(id), Question: form.Title}
		for _, option := range form.Options {
			q.Options = append(q.Options, InputOption{Label: option})
		}
		ap.Questions = append(ap.Questions, q)
	}
	a.approvals = append(a.approvals, ap)
}

func (a *App) finishAsyncForm(s *Session, ap *Approval) {
	if s.answeredForms == nil {
		s.answeredForms = make(map[string]bool)
	}
	s.answeredForms[ap.AsyncItem] = true
	a.removeApproval(ap.ReqID)
}

func (a *App) resolveAsyncReply(s *Session, text string) {
	answers := parseAsyncReply(text)
	if len(answers) == 0 {
		return
	}
	for i := len(a.approvals) - 1; i >= 0; i-- {
		ap := a.approvals[i]
		if ap.ThreadID != s.Info.ID || ap.AsyncItem == "" {
			continue
		}
		ap.Questions = slices.DeleteFunc(ap.Questions, func(q InputQuestion) bool {
			return slices.ContainsFunc(answers, func(reply asyncReply) bool { return reply.ID == q.ID })
		})
		if len(ap.Questions) == 0 {
			a.finishAsyncForm(s, ap)
		}
	}
}

func (a *App) answerAsyncForm(ap *Approval, value string) {
	s, cli := a.session(ap.ThreadID), a.cli
	if s == nil || ap.Busy {
		return
	}
	if value != "submit" {
		a.finishAsyncForm(s, ap)
		return
	}
	if cli == nil || s.Loading || s.WriterBusy || s.Active && s.TurnID == "" || a.gitCheckoutBusy {
		a.setNotice("暂时无法提交，请稍后重试")
		return
	}
	text := encodeAsyncAnswers(ap.Questions)
	if text == "" {
		a.setNotice("请回答每个问题，或选择跳过")
		return
	}
	ap.Busy = true
	a.sendToSession(cli, s, text, a.turnOptions(nil), func(err error) {
		if err != nil {
			ap.Busy = false
			a.setNotice("提交失败：" + err.Error())
			return
		}
		a.finishAsyncForm(s, ap)
	})
}

func encodeAsyncAnswers(questions []InputQuestion) string {
	replies := make([]asyncReply, 0, len(questions))
	for _, q := range questions {
		answer := strings.TrimSpace(q.Answer)
		if answer == "" && q.Skipped {
			answer = "（已跳过）"
		}
		if answer == "" {
			return ""
		}
		question := q.Question
		if len(question) > 512 {
			end := 512
			for !utf8.RuneStart(question[end]) {
				end--
			}
			question = question[:end]
		}
		question = strings.NewReplacer("\n", " ", "\r", " ").Replace(question)
		replies = append(replies, asyncReply{ID: q.ID, Question: question, Answer: answer})
	}
	payload, _ := json.Marshal(replies)
	return asyncReplyStart + "\n" + string(payload) + "\n" + asyncReplyEnd
}
