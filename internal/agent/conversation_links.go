package agent

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *App) openConversationLink(services *ui.Context, cwd, destination string) {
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

func (a *App) conversationLinkMenu(m *ui.Menu, services *ui.Context, cwd, destination string) {
	switch messageLinkKind(destination) {
	case "link":
		m.Item("复制链接地址").OnClick(a.action(func() {
			services.WriteClipboard(destination)
		}))
		if u, err := url.Parse(destination); err == nil && webAddress(u) && a.linkPreviews[destination] == nil {
			m.Item("获取网页标题和图标").OnClick(a.action(func() {
				a.sitePreview(destination)
			}))
		}
		m.Separator()
	case "file", "skill":
		if path, _ := conversationFile(cwd, destination); path != "" {
			m.Item(revealFileLabel()).OnClick(a.action(func() {
				a.revealFile(path)
			}))
			m.Separator()
		}
	}
	m.EditItems()
}

// fileURLPath converts a file URL's slash path to the native path.
func fileURLPath(link *url.URL) string {
	name := link.Path
	if filepath.Separator == '\\' {
		if link.Host != "" && !strings.EqualFold(link.Host, "localhost") {
			name = "//" + link.Host + name
		}
		if len(name) > 3 && name[0] == '/' && hasDrivePath(name[1:]) {
			name = name[1:]
		}
	}
	return filepath.FromSlash(name)
}

func hasDrivePath(path string) bool {
	return len(path) >= 3 && ((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) && path[1] == ':' && (path[2] == '/' || path[2] == '\\')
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
	if filepath.Separator == '\\' && (hasDrivePath(target) || strings.HasPrefix(target, `\\`)) {
		return filepath.Clean(target), line
	}
	link, err := url.Parse(target)
	if err != nil || link.Path == "" || link.User != nil ||
		link.Scheme != "" && link.Scheme != "file" ||
		link.Host != "" && (link.Scheme != "file" || filepath.Separator != '\\' && !strings.EqualFold(link.Host, "localhost")) {
		return "", 0
	}
	path := fileURLPath(link)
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
