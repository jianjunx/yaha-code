package agent

import (
	"strings"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// engineCatalog is what an engine says it carries, as the extension page and
// the $ picker read it. Not every engine can say: Codex answers questions on
// demand, Claude Code announces a catalog when a conversation starts.
type engineCatalog struct {
	Commands       []string `json:"commands"`
	Skills         []string `json:"skills"`
	Agents         []string `json:"agents"`
	Directories    []string `json:"directories"`
	Model          string   `json:"model"`
	Native         bool     `json:"native"`
	PermissionMode string   `json:"permissionMode"`
	MCPServers     []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Source string `json:"source"`
	} `json:"mcpServers"`
	Plugins []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Source  string `json:"source"`
	} `json:"plugins"`
}

// catalogFor is the catalog the conversation's engine last announced.
func (a *App) catalogFor(thread string) (engineCatalog, bool) {
	if thread == "" {
		return engineCatalog{}, false
	}
	catalog, ok := a.catalogs[thread]
	return catalog, ok
}

func (a *App) currentCatalog() (engineCatalog, bool) {
	if a.current == nil {
		return engineCatalog{}, false
	}
	return a.catalogFor(a.current.Info.ID)
}

// claudeSession reports that the open conversation belongs to Claude Code.
func (a *App) claudeSession() bool {
	if a.current == nil {
		return false
	}
	cli := a.backendForSession(a.current)
	return cli != nil && cli.Kind() == agentapi.KindClaude
}

// catalogItems turns a Claude catalog into $ candidates. Its commands and
// skills are asked for by name — "/name" is exactly how that CLI takes them —
// so they enter the draft as text rather than as a file reference.
func catalogItems(catalog engineCatalog) []codex.UserPart {
	var items []codex.UserPart
	// The CLI lists a skill both as a command and as a skill; one entry is
	// enough, and asking for it is the same either way.
	seen := map[string]bool{}
	for _, name := range catalog.Skills {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, codex.UserPart{Type: "skill", Name: name, Path: "claude://" + name})
	}
	for _, name := range catalog.Commands {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, codex.UserPart{Type: "command", Name: name, Path: "claude://" + name})
	}
	return items
}

// claudeExtensions is what the extension page shows for a Claude
// conversation. That CLI keeps its own plugins, MCP servers and skills under
// ~/.claude, and its config is not the Codex config API this page drives, so
// the honest thing is to report what the session actually loaded.
func (a *App) claudeExtensions() {
	catalog, ok := a.currentCatalog()
	settingsCard(kit.Wrench, "Claude Code 扩展", nil, func() {

		if !a.claudeSession() || !ok {
			ui.Text("打开 Claude Code 会话后，可查看该会话加载的插件、MCP 服务与技能。").
				Style(s.TextColor(design.Muted), s.FontSize(design.SizeSM)).Selectable()
			return
		}
		ui.Text("插件、MCP 服务与技能由 Claude Code 自己从 ~/.claude 读取，这里只列出本会话实际加载了什么。").
			Style(s.TextColor(design.Muted), s.FontSize(12)).Selectable()
		line := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.TextColor(design.Ink3), s.Width(48))
				ui.Text(value).Style(s.FontSize(12), s.TextColor(design.Ink), s.Grow(1)).Selectable()
			})
		}
		line("模型", catalog.Model)
		line("技能", strings.Join(catalog.Skills, "、"))
		line("命令", strings.Join(catalog.Commands, "、"))
		line("子代理", strings.Join(catalog.Agents, "、"))
		var servers []string
		for _, server := range catalog.MCPServers {
			servers = append(servers, server.Name+"（"+mcpStatusLabel(server.Status)+"）")
		}
		line("MCP", strings.Join(servers, "、"))
		var plugins []string
		for _, plugin := range catalog.Plugins {
			label := plugin.Name
			if plugin.Version != "" {
				label += " " + plugin.Version
			}
			plugins = append(plugins, label)
		}
		line("插件", strings.Join(plugins, "、"))
		line("目录", strings.Join(catalog.Directories, "、"))
	})
}

func mcpStatusLabel(status string) string {
	switch status {
	case "connected":
		return "已连接"
	case "needs-auth":
		return "待授权"
	case "failed", "error":
		return "连接失败"
	case "pending":
		return "正在连接"
	}
	if status == "" {
		return "未知"
	}
	return status
}
