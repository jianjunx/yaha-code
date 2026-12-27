package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ItemKind is the discriminator of a thread item.
type ItemKind string

// Item kinds the app renders.
const (
	KindUserMessage      ItemKind = "userMessage"
	KindAgentMessage     ItemKind = "agentMessage"
	KindReasoning        ItemKind = "reasoning"
	KindCommand          ItemKind = "commandExecution"
	KindFileChange       ItemKind = "fileChange"
	KindPlan             ItemKind = "plan"
	KindMCPTool          ItemKind = "mcpToolCall"
	KindDynamicTool      ItemKind = "dynamicToolCall"
	KindWebSearch        ItemKind = "webSearch"
	KindImageView        ItemKind = "imageView"
	KindCompaction       ItemKind = "contextCompaction"
	KindEnteredReview    ItemKind = "enteredReviewMode"
	KindExitedReview     ItemKind = "exitedReviewMode"
	KindFunctionOutput   ItemKind = "functionCallOutput"
	KindHookPrompt       ItemKind = "hookPrompt"
	KindImageGeneration  ItemKind = "imageGeneration"
	KindCollabTool       ItemKind = "collabAgentToolCall"
	KindSubAgentActivity ItemKind = "subAgentActivity"
	KindSleep            ItemKind = "sleep"
)

// UserPart is one element of a user message.
type UserPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Path string `json:"path"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

// Change is one file in a patch.
type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Diff string `json:"diff"`
}

// The app server sends a tagged kind object. Older histories used a string.
func (c *Change) UnmarshalJSON(data []byte) error {
	var v struct {
		Path, Diff string
		Kind       json.RawMessage
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*c = Change{Path: v.Path, Diff: v.Diff}
	if len(v.Kind) == 0 {
		return nil
	}
	if v.Kind[0] != '{' {
		return json.Unmarshal(v.Kind, &c.Kind)
	}
	var kind struct {
		Type     string
		MovePath string `json:"move_path"`
	}
	if err := json.Unmarshal(v.Kind, &kind); err != nil {
		return err
	}
	c.Kind = kind.Type
	if kind.MovePath != "" {
		c.Path = kind.MovePath
	}
	return nil
}

// Additions and Deletions count the diff lines.
func (c Change) Additions() int {
	n := 0
	for _, line := range strings.Split(c.Diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			n++
		}
	}
	return n
}

// Deletions counts removed lines.
func (c Change) Deletions() int {
	n := 0
	for _, line := range strings.Split(c.Diff, "\n") {
		if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			n++
		}
	}
	return n
}

// RelativePath trims the working directory from the path.
func (c Change) RelativePath(cwd string) string {
	if cwd != "" && strings.HasPrefix(c.Path, cwd) {
		return strings.TrimPrefix(strings.TrimPrefix(c.Path, cwd), "/")
	}
	return c.Path
}

type UserReply struct {
	Question string
	Answer   string
}

type AsyncQuestion struct {
	Title   string
	Options []string
}

// Item is one unit of conversation, normalized across the server's union
// types so views can switch on Kind without decoding raw JSON.
type Item struct {
	ID             string
	TurnID         string
	Kind           ItemKind
	Status         string
	Text           string
	Phase          string
	AsyncQuestions []AsyncQuestion
	ComposerText   string `json:"-"` // original inline references for a locally sent message

	Inputs  []UserPart
	Replies []UserReply
	Summary []string
	Detail  []string

	Command        string
	CommandActions []CommandAction `json:",omitempty"`
	CWD            string
	Output         string
	ExitCode       *int

	Changes []Change

	Tool   string
	Server string
	Args   string
	Result string

	StartedAt   time.Time
	CompletedAt time.Time
	Duration    time.Duration

	// Complete reports that the server sent the item's final form.
	Complete bool

	// stream is the growing text of a turn still streaming, kept beside the
	// fields it fills: nil once the turn's last snapshot replaced them.
	stream *streams
}

// CommandAction is the app-server's best-effort description of one shell action.
type CommandAction struct {
	Type, Name, Path, Query string
}

// ParseItem decodes one ThreadItem.
func ParseItem(raw json.RawMessage) *Item {
	var head struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil
	}
	it := &Item{ID: head.ID, Kind: ItemKind(head.Type), Complete: true}
	switch it.Kind {
	case KindUserMessage:
		var v struct {
			Content []UserPart `json:"content"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Inputs = v.Content
		for _, p := range v.Content {
			if p.Type == "text" {
				if it.Text != "" {
					it.Text += "\n\n"
				}
				it.Text += p.Text
			}
		}
	case KindAgentMessage:
		var v struct {
			Text      string          `json:"text"`
			Phase     string          `json:"phase"`
			Delivery  string          `json:"delivery"`
			Questions []AsyncQuestion `json:"questions"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Text, it.Phase = v.Text, v.Phase
		if v.Delivery == "async" && len(v.Questions) > 0 {
			it.AsyncQuestions = v.Questions
		}
	case KindReasoning:
		var v struct {
			Summary []string `json:"summary"`
			Content []string `json:"content"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Summary, it.Detail = v.Summary, v.Content
	case KindCommand:
		var v struct {
			Command    string          `json:"command"`
			Actions    []CommandAction `json:"commandActions"`
			CWD        string          `json:"cwd"`
			Status     string          `json:"status"`
			Output     *string         `json:"aggregatedOutput"`
			ExitCode   *int            `json:"exitCode"`
			DurationMs int64           `json:"durationMs"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Command, it.CWD, it.Status = v.Command, v.CWD, v.Status
		it.CommandActions = v.Actions
		it.ExitCode = v.ExitCode
		if v.Output != nil {
			it.Output = *v.Output
		}
		it.Duration = time.Duration(v.DurationMs) * time.Millisecond
	case KindFileChange:
		var v struct {
			Changes []Change `json:"changes"`
			Status  string   `json:"status"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Changes, it.Status = v.Changes, v.Status
	case KindPlan:
		var v struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Text = v.Text
	case KindMCPTool, KindDynamicTool, KindCollabTool:
		var v struct {
			Server     string          `json:"server"`
			Tool       string          `json:"tool"`
			Status     string          `json:"status"`
			Arguments  json.RawMessage `json:"arguments"`
			Result     json.RawMessage `json:"result"`
			DurationMs int64           `json:"durationMs"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Server, it.Tool, it.Status = v.Server, v.Tool, v.Status
		it.Args = compactJSON(v.Arguments)
		it.Result = compactJSON(v.Result)
		it.Duration = time.Duration(v.DurationMs) * time.Millisecond
	case KindWebSearch:
		var v struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Text = v.Query
	case KindImageGeneration:
		var v struct {
			Status, SavedPath, Result string
		}
		_ = json.Unmarshal(raw, &v)
		it.Status, it.Text = v.Status, v.SavedPath
		// Older servers returned the encoded image instead of a saved path.
		if v.Result != "" {
			it.Result = v.Result
			if !strings.HasPrefix(it.Result, "data:") {
				it.Result = "data:image/png;base64," + it.Result
			}
		}
	case KindImageView:
		var v struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Text = v.Path
	case KindCompaction:
		it.Text = "压缩了上下文"
	case KindHookPrompt:
		var v struct {
			Fragments []struct{ Text string }
		}
		_ = json.Unmarshal(raw, &v)
		var fragments []string
		for _, fragment := range v.Fragments {
			fragments = append(fragments, fragment.Text)
		}
		it.Text = strings.Join(fragments, "\n\n")
	case KindEnteredReview:
		it.Text = "开始审查"
	case KindExitedReview:
		it.Text = "结束审查"
	case KindFunctionOutput:
		var v struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &v)
		it.Text = v.Name
	}
	if it.Status != "" {
		it.Complete = it.Status != "inProgress" && it.Status != "pending"
	}
	return it
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// stream is how a field of an item grows a delta at a time. Concatenating a
// string copies everything before it on every delta, which a turn of n bytes
// pays n²/2 for; a Builder grows geometrically, and its String aliases the
// buffer, so naming the field costs nothing per delta.
type stream struct {
	buf strings.Builder
	// out is the value the field held when buf last wrote it. A newer
	// snapshot of the item sets the field from outside, and then the two
	// differ: the buffer starts over from what the field says.
	out string
}

func (s *stream) add(field *string, delta string) {
	if s.out != *field {
		s.buf.Reset()
		s.buf.Grow(len(*field) + len(delta))
		s.buf.WriteString(*field)
	}
	s.buf.WriteString(delta)
	*field = s.buf.String()
	s.out = *field
}

// streams are the fields an item grows while a turn streams, made the first
// time a delta arrives: an item read from a finished turn needs none.
type streams struct {
	text, output    stream
	summary, detail []*stream
}

// streamOf returns the item's buffers, making them on first use.
func (it *Item) streamOf() *streams {
	if it.stream == nil {
		it.stream = &streams{}
	}
	return it.stream
}

// ResetStream drops the buffers a streaming turn grew. A snapshot replacing
// the item's fields is what calls it: the next delta starts over from the
// snapshot's text, and the old buffer, holding the reply as it was, goes.
func (it *Item) ResetStream() { it.stream = nil }

// AppendDelta appends streamed text for agent messages, plans and reasoning.
func (it *Item) AppendDelta(kind string, delta string, summaryIndex int) {
	s := it.streamOf()
	switch kind {
	case "agent":
		s.text.add(&it.Text, delta)
	case "plan":
		s.text.add(&it.Text, delta)
	case "reasoning":
		for len(it.Summary) <= summaryIndex {
			it.Summary = append(it.Summary, "")
		}
		for len(s.summary) <= summaryIndex {
			s.summary = append(s.summary, &stream{})
		}
		s.summary[summaryIndex].add(&it.Summary[summaryIndex], delta)
	case "reasoningText":
		for len(it.Detail) <= summaryIndex {
			it.Detail = append(it.Detail, "")
		}
		for len(s.detail) <= summaryIndex {
			s.detail = append(s.detail, &stream{})
		}
		s.detail[summaryIndex].add(&it.Detail[summaryIndex], delta)
	case "output":
		s.output.add(&it.Output, delta)
	}
}

// Title is a short human label for chips and menus.
func (it *Item) Title() string {
	switch it.Kind {
	case KindCommand:
		return firstLine(it.Command)
	case KindFileChange:
		if len(it.Changes) == 1 {
			return it.Changes[0].Path
		}
		return fmt.Sprintf("%d 个文件", len(it.Changes))
	case KindMCPTool:
		if it.Server != "" {
			return it.Server + " · " + it.Tool
		}
		return it.Tool
	case KindDynamicTool, KindCollabTool:
		return it.Tool
	case KindWebSearch:
		return it.Text
	case KindPlan:
		return "计划"
	case KindReasoning:
		return "思考"
	case KindCompaction:
		return "上下文已压缩"
	}
	return string(it.Kind)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}
