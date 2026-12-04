package agent

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *App) openConversationLink(services ui.Services, cwd, destination string) {
	link, err := url.Parse(destination)
	if err == nil {
		switch link.Scheme {
		case "http", "https", "mailto":
			services.OpenURL(destination)
			return
		}
	}
	path, line := conversationFile(cwd, destination)
	if path != "" {
		a.openFile(path, line, true, isMarkdownPath(path))
	}
}

func conversationFile(cwd, destination string) (string, int) {
	target, fragment, _ := strings.Cut(strings.TrimSpace(destination), "#")
	if target == "" {
		return "", 0
	}

	// Codex links can end in :line or :line:column, or use a #L42 anchor.
	line := 0
	if base, suffix, ok := cutLineSuffix(target); ok {
		target, line = base, suffix
		if base, suffix, ok := cutLineSuffix(target); ok {
			target, line = base, suffix
		}
	}
	if strings.HasPrefix(fragment, "L") {
		first, _, _ := strings.Cut(fragment[1:], "-")
		if n, err := strconv.Atoi(first); err == nil && n > 0 {
			line = n
		}
	}
	link, err := url.Parse(target)
	if err != nil || link.Path == "" || link.User != nil ||
		link.Scheme != "" && link.Scheme != "file" ||
		link.Host != "" && (link.Scheme != "file" || link.Host != "localhost") {
		return "", 0
	}
	path := filepath.FromSlash(link.Path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return path, line
}

func cutLineSuffix(path string) (string, int, bool) {
	index := strings.LastIndexByte(path, ':')
	if index <= 0 {
		return path, 0, false
	}
	n, err := strconv.Atoi(path[index+1:])
	return path[:index], n, err == nil && n > 0
}
