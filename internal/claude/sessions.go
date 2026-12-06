package claude

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"my-codex/internal/codex"
)

// Claude stores one transcript per conversation under ~/.claude/projects,
// in a directory named after the working directory with its separators
// flattened into dashes. Those files are the thread list and the history.

type transcriptFile struct {
	ID      string
	Path    string
	ModTime time.Time
}

func projectsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// encodeProjectDir is the CLI's folder naming: /a/b becomes -a-b. The CLI
// resolves symlinks first, so /tmp lands under -private-tmp; the same
// resolution has to happen here or a conversation's file is looked for in
// the wrong folder.
func encodeProjectDir(cwd string) string {
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	cwd = strings.TrimRight(filepath.Clean(cwd), "/")
	return strings.ReplaceAll(cwd, string(filepath.Separator), "-")
}

// validSessionID keeps an id to the shape the CLI writes: a 36-character
// UUID. Every id that reaches a path goes through it, so a crafted id cannot
// walk out of ~/.claude/projects with "..".
func validSessionID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}

// findTranscript locates a conversation by id alone, for a cwd that has
// since moved or been spelled differently.
func findTranscript(id string) (string, bool) {
	if !validSessionID(id) {
		return "", false
	}
	for _, f := range transcripts() {
		if f.ID == id {
			return f.Path, true
		}
	}
	return "", false
}

// transcriptPath is where a session's history lives, given its working
// directory.
func transcriptPath(id, cwd string) (string, error) {
	root := projectsRoot()
	if root == "" {
		return "", errors.New("找不到 Claude Code 数据目录")
	}
	if !validSessionID(id) {
		return "", errors.New("会话 id 不是 Claude Code 的会话编号")
	}
	if cwd == "" {
		return "", errors.New("会话缺少工作目录")
	}
	return filepath.Join(root, encodeProjectDir(cwd), id+".jsonl"), nil
}

// transcripts lists every stored conversation, newest first.
func transcripts() []transcriptFile {
	root := projectsRoot()
	if root == "" {
		return nil
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []transcriptFile
	for _, dir := range dirs {
		if !dir.IsDir() || dir.Name() == "trash" {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, dir.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".jsonl") {
				continue
			}
			id := strings.TrimSuffix(name, ".jsonl")
			if !validSessionID(id) {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			out = append(out, transcriptFile{ID: id, Path: filepath.Join(root, dir.Name(), name), ModTime: info.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out
}

// entry is one line of a transcript.
type entry struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	UUID        string `json:"uuid"`
	SessionID   string `json:"sessionId"`
	CWD         string `json:"cwd"`
	IsSidechain bool   `json:"isSidechain"`
	// IsMeta marks a message the CLI wrote into the turn itself rather than
	// one a person typed; SourceToolUseID names the tool call that produced it.
	IsMeta          bool            `json:"isMeta"`
	SourceToolUseID string          `json:"sourceToolUseID"`
	Timestamp       string          `json:"timestamp"`
	Message         json.RawMessage `json:"message"`
	Summary         string          `json:"summary"`
}

// injected reports whether a user entry was written by the CLI for the model
// rather than typed by a person: it is flagged isMeta, or names the tool call
// whose output it carries.
func injected(e entry) bool {
	return e.IsMeta || e.SourceToolUseID != ""
}

// readTranscriptInfo reads only what the sidebar needs: who, where and when.
func readTranscriptInfo(path string) (codex.SessionInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return codex.SessionInfo{}, err
	}
	defer file.Close()
	info := codex.SessionInfo{
		ID:        strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Status:    "idle",
	}
	if st, err := file.Stat(); err == nil {
		info.UpdatedAt = st.ModTime()
		info.CreatedAt = st.ModTime()
	}
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	firstStamp := ""
	for n := 0; sc.Scan() && n < 300; n++ {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil || e.IsSidechain {
			continue
		}
		if firstStamp == "" && e.Timestamp != "" {
			firstStamp = e.Timestamp
		}
		if info.CWD == "" && e.CWD != "" {
			info.CWD = e.CWD
		}
		switch e.Type {
		case "summary":
			if info.Name == "" && e.Summary != "" {
				info.Name = e.Summary
			}
		case "user":
			// Same rule as the history: an injected message must not become
			// the preview the sidebar shows.
			if info.Preview == "" && !injected(e) {
				if msg, ok := decodeMessage(e.Message); ok {
					if text := firstText(msg.Content); text != "" {
						info.Preview = text
					}
				}
			}
		case "assistant":
			if msg, ok := decodeMessage(e.Message); ok && msg.Model != "" {
				info.Model = msg.Model
			}
		}
		if info.Preview != "" && info.Name != "" && info.CWD != "" && firstStamp != "" {
			break
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, firstStamp); err == nil {
		info.CreatedAt = t
	}
	return info, nil
}

// readTranscript rebuilds a conversation's turns from its transcript.
func readTranscript(path string) (codex.SessionInfo, []codex.Turn, error) {
	file, err := os.Open(path)
	if err != nil {
		return codex.SessionInfo{}, nil, err
	}
	defer file.Close()

	info := codex.SessionInfo{
		ID:        strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Status:    "idle",
	}
	if st, err := file.Stat(); err == nil {
		info.UpdatedAt = st.ModTime()
		info.CreatedAt = st.ModTime()
	}

	var turns []codex.Turn
	var cur *codex.Turn
	// curAt is when the current turn last did anything. A turn ends then,
	// not when the next message arrives: a conversation left overnight and
	// picked up in the morning did not take the eleven hours in between.
	var curAt time.Time
	tools := map[string]*codex.Item{}

	flush := func(next time.Time) {
		if cur == nil {
			return
		}
		end := curAt
		if end.IsZero() {
			end = next
		}
		cur.CompletedAt = end
		if cur.Duration == 0 && cur.CompletedAt.After(cur.StartedAt) {
			cur.Duration = cur.CompletedAt.Sub(cur.StartedAt)
		}
		if cur.Status == "" {
			cur.Status = "completed"
		}
		turns = append(turns, *cur)
		cur = nil
	}

	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 0, 64<<10), 32<<20)
	for sc.Scan() {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil || e.IsSidechain {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, e.Timestamp)
		if info.CWD == "" && e.CWD != "" {
			info.CWD = e.CWD
		}
		switch e.Type {
		case "summary":
			if e.Summary != "" {
				info.Name = e.Summary
			}
		case "user":
			msg, ok := decodeMessage(e.Message)
			if !ok {
				continue
			}
			blocks := decodeBlocks(msg.Content)
			// isMeta (or a source tool call) marks a message the CLI injected
			// into the turn — a skill's body, a hook's answer, a context note —
			// which the model reads as a user message but nobody typed. Such a
			// body can be tens of thousands of characters, so showing it as a
			// bubble buries the real conversation. It is not a turn of its own,
			// but its blocks still carry tool results.
			if !injected(e) {
				hasText := false
				for _, b := range blocks {
					if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
						hasText = true
					}
				}
				if hasText {
					// A message a person typed opens the next turn.
					flush(at)
					cur = &codex.Turn{ID: firstNonEmpty(e.UUID, e.SessionID), Status: "completed", StartedAt: at}
					curAt = at
					turnID := cur.ID
					item := &codex.Item{ID: firstNonEmpty(e.UUID, "user"), TurnID: turnID,
						Kind: codex.KindUserMessage, Status: "completed", Complete: true}
					for _, b := range blocks {
						if b.Type == "text" {
							if item.Text != "" {
								item.Text += "\n\n"
							}
							item.Text += b.Text
						}
					}
					item.Inputs = userParts(blocks)
					cur.Items = append(cur.Items, item)
					if info.Preview == "" {
						info.Preview = item.Text
					}
					continue
				}
			}
			for _, b := range blocks {
				if b.Type != "tool_result" {
					continue
				}
				finishStoredTool(tools, b)
			}
			if cur != nil && !at.IsZero() {
				curAt = at
			}
		case "assistant":
			msg, ok := decodeMessage(e.Message)
			if !ok {
				continue
			}
			if msg.Model != "" {
				info.Model = msg.Model
			}
			if cur == nil {
				cur = &codex.Turn{ID: firstNonEmpty(e.UUID, "turn"), Status: "completed", StartedAt: at}
			}
			if !at.IsZero() {
				curAt = at
			}
			blocks := decodeBlocks(msg.Content)
			for i, b := range blocks {
				bid := e.UUID
				if i > 0 {
					bid = fmt.Sprintf("%s-%d", bid, i)
				}
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) == "" {
						continue
					}
					item := agentItemWith(bid, b.Text)
					item.TurnID = cur.ID
					cur.Items = append(cur.Items, item)
				case "thinking":
					if strings.TrimSpace(b.Thinking) == "" {
						continue
					}
					item := reasoningItem(bid + ":thinking")
					item.Detail = []string{b.Thinking}
					item.TurnID = cur.ID
					cur.Items = append(cur.Items, item)
				case "tool_use":
					item := toolItem(b)
					if item == nil {
						continue
					}
					item.TurnID = cur.ID
					cur.Items = append(cur.Items, item)
					tools[b.ID] = item
				}
			}
		}
	}
	flush(info.UpdatedAt)
	if info.UpdatedAt.IsZero() && len(turns) > 0 {
		info.UpdatedAt = turns[len(turns)-1].CompletedAt
	}
	if info.CreatedAt.IsZero() && len(turns) > 0 {
		info.CreatedAt = turns[0].StartedAt
	}
	info.Agent = "claude"
	return info, turns, nil
}

func finishStoredTool(tools map[string]*codex.Item, b block) {
	item := tools[b.ToolUseID]
	if item == nil {
		return
	}
	delete(tools, b.ToolUseID)
	item.Output = toolOutput(b.Content)
	if item.Kind == codex.KindCommand {
		exit := 0
		if b.IsError {
			exit = 1
			item.Status = "failed"
		} else {
			item.Status = "completed"
		}
		item.ExitCode = &exit
	} else if b.IsError {
		item.Status = "failed"
	} else {
		item.Status = "completed"
	}
	item.Complete = true
}

func decodeMessage(raw json.RawMessage) (message, bool) {
	if len(raw) == 0 {
		return message{}, false
	}
	var m message
	if err := json.Unmarshal(raw, &m); err != nil {
		return message{}, false
	}
	if m.Role == "" && len(m.Content) == 0 {
		return message{}, false
	}
	return m, true
}

func firstText(raw json.RawMessage) string {
	for _, b := range decodeBlocks(raw) {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			return b.Text
		}
	}
	return ""
}

func userParts(blocks []block) []codex.UserPart {
	var parts []codex.UserPart
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, codex.UserPart{Type: "text", Text: b.Text})
		}
	}
	return parts
}
