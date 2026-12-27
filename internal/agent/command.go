package agent

import (
	"path"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"mvdan.cc/sh/v3/syntax"

	"my-codex/internal/codex"
	"my-codex/internal/kit"
)

type commandHeading struct {
	icon           *ui.SVG
	action, target string
	more           int
}

func describeCommand(it *codex.Item) commandHeading {
	h := commandHeading{icon: kit.Terminal}
	if actions := it.CommandActions; len(actions) > 0 {
		a := actions[0]
		switch a.Type {
		case "read":
			h.icon, h.action, h.target = kit.FileText, "读取", a.Name
			if h.target == "" {
				h.target = fileTarget(a.Path)
			}
		case "search":
			h.icon, h.action, h.target = kit.Search, "搜索", a.Query
		case "listFiles":
			h.icon, h.action, h.target = kit.FolderOpen, "列出文件", a.Path
			if h.target == "" {
				h.target = "."
			}
		}
		h.more = len(actions) - 1
	}
	if h.target == "" {
		h = shellHeading(strings.TrimSpace(it.Command))
	}
	h.target = strings.Join(strings.Fields(h.target), " ")
	if h.target == "" {
		h.target = "命令"
	}
	if utf8.RuneCountInString(h.target) > 48 {
		h.target = string([]rune(h.target)[:47]) + "…"
	}
	return h
}

func fileTarget(name string) string {
	if name == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(name, "\\", "/"))
}

// Count top-level commands and pipelines only. A quoted pattern, command
// substitution or here-document can contain its own separators.
func commandCount(stmt *syntax.Stmt) int {
	if bin, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
		return commandCount(bin.X) + commandCount(bin.Y)
	}
	return 1
}

// Only parse syntax for display. Never expand variables, evaluate substitutions
// or use the heading as the command for execution, approval or copying.
func shellHeading(src string) commandHeading {
	h := commandHeading{icon: kit.Terminal}
	// Keep very large scripts out of the chat layout path.
	if len(src) > 64<<10 {
		h.target = "长命令"
		return h
	}
	src = unwrapShell(src)
	h.target, _, _ = strings.Cut(src, "\n")
	file, err := syntax.NewParser().Parse(strings.NewReader(src), "")
	if err != nil || len(file.Stmts) == 0 {
		return h
	}
	for _, stmt := range file.Stmts {
		h.more += commandCount(stmt)
	}
	h.more--
	stmt := file.Stmts[0]
	for {
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		stmt = bin.X
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return h
	}
	args := call.Args
	word := func(i int) string {
		w := args[i]
		text := src[w.Pos().Offset():w.End().Offset()]
		if len(text) >= 2 && (text[0] == '\'' || text[0] == '"') && text[0] == text[len(text)-1] {
			return text[1 : len(text)-1]
		}
		return text
	}
	name := path.Base(word(0))
	h.target = src[args[0].Pos().Offset():call.End().Offset()]
	for _, r := range stmt.Redirs {
		if (r.Op != syntax.RdrOut && r.Op != syntax.AppOut) || (r.N != nil && r.N.Value != "1") {
			continue
		}
		dst := strings.Trim(src[r.Word.Pos().Offset():r.Word.End().Offset()], "'\"")
		if dst == "/dev/null" {
			continue
		}
		// Do not present a redirected command as a read-only operation.
		if name == "cat" {
			h.icon, h.action, h.target = kit.FileCode, "写入", fileTarget(dst)
			if r.Op == syntax.AppOut {
				h.action = "追加到"
			}
		} else {
			h.target = strings.TrimSuffix(src[stmt.Pos().Offset():stmt.End().Offset()], ";")
		}
		return h
	}
	if len(args) < 2 {
		return h
	}
	last := word(len(args) - 1)
	switch name {
	case "head", "tail", "cat", "less", "sed":
		if strings.HasPrefix(last, "-") || name == "sed" && len(args) < 3 {
			break
		}
		h.icon, h.action, h.target = kit.FileText, "读取", fileTarget(last)
		if name == "sed" && (strings.HasPrefix(word(1), "-i") || strings.HasPrefix(word(1), "--in-place")) {
			h.icon, h.action = kit.FileCode, "编辑"
		}
	case "rg", "grep":
		for i := 1; i < len(args); i++ {
			switch word(i) {
			case "-g", "--glob", "-t", "--type", "-A", "-B", "-C", "--context", "--max-count", "-m", "--type-not":
				i++
				continue
			case "--files":
				h.icon, h.action, h.target = kit.FolderOpen, "列出文件", "."
				if i+1 < len(args) && !strings.HasPrefix(last, "-") {
					h.target = last
				}
				return h
			}
			if !strings.HasPrefix(word(i), "-") {
				h.icon, h.action, h.target = kit.Search, "搜索", word(i)
				break
			}
		}
	case "ls":
		h.icon, h.action, h.target = kit.FolderOpen, "列出文件", "."
		if !strings.HasPrefix(last, "-") {
			h.target = last
		}
	case "python", "python3":
		if word(1) == "-" || word(1) == "-c" {
			h.icon, h.action, h.target = kit.Code, "运行", "Python 脚本"
		}
	case "git":
		h.icon = kit.GitBranch
		if word(1) == "diff" {
			h.icon = kit.GitCompare
		}
	}
	return h
}

// Codex delivers the shell invocation as a display string. Peel just the
// familiar shell -c envelope, retaining the exact original in the item.
func unwrapShell(src string) string {
	shell, rest, ok := strings.Cut(src, " ")
	if !ok {
		return src
	}
	switch path.Base(shell) {
	case "zsh", "bash", "sh", "fish", "dash":
	default:
		return src
	}
	flag, body, ok := strings.Cut(strings.TrimSpace(rest), " ")
	if !ok || (flag != "-lc" && flag != "-c" && flag != "-cl") {
		return src
	}
	body = strings.TrimSpace(body)
	if len(body) < 2 || body[0] != body[len(body)-1] {
		return body
	}
	switch body[0] {
	case '"':
		return shellUnescape.Replace(body[1 : len(body)-1])
	case '\'':
		return strings.ReplaceAll(body[1:len(body)-1], "'\\''", "'")
	}
	return body
}

var shellUnescape = strings.NewReplacer("\\\\", "\\", "\\\"", "\"", "\\$", "$", "\\\x60", "\x60")
