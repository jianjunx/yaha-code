package agent

import (
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/url"
	"slices"
	"strings"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (f *settingsForm) server() (agentapi.MCPServer, error) {
	s := agentapi.MCPServer{Name: strings.TrimSpace(f.name)}
	target := strings.TrimSpace(f.target)
	if s.Name == "" || strings.ContainsAny(s.Name, "\r\n\x00") || target == "" || strings.ContainsAny(target, "\r\n\x00") {
		return s, errors.New("请填写服务器名称和地址或命令")
	}
	if strings.Contains(target, "://") {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return s, errors.New("请使用有效的 HTTP 或 HTTPS 地址")
		}
		if strings.TrimSpace(f.detail) != "" {
			return s, errors.New("HTTP 服务无需命令参数")
		}
		s.URL = target
	} else {
		s.Command = target
		if f.detail != "" {
			s.Args = strings.Split(strings.TrimSuffix(strings.ReplaceAll(f.detail, "\r\n", "\n"), "\n"), "\n")
		}
	}
	return s, nil
}

// Editing a server preserves its hidden authentication settings. Keep those
// settings bound to the original HTTP origin, including its effective port.
func sameMCPOrigin(before, after string) bool {
	origin := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return ""
		}
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	}
	old := origin(before)
	return old != "" && old == origin(after)
}

func replaceServerFields(current, fields map[string]any) (map[string]any, error) {
	if current == nil {
		return nil, errors.New("未找到服务器")
	}
	// Do not migrate credentials, headers or process environment to another transport.
	if (current["url"] != nil) != (fields["url"] != nil) {
		return nil, errors.New("切换传输方式请新建服务器")
	}
	if current["url"] != nil {
		oldURL, _ := current["url"].(string)
		nextURL, _ := fields["url"].(string)
		if !sameMCPOrigin(oldURL, nextURL) {
			return nil, errors.New("更换协议、主机或端口请新建 MCP 服务器并重新配置认证信息")
		}
	}
	next := maps.Clone(current)
	delete(next, "args")
	maps.Copy(next, fields)
	return next, nil
}

func (a *App) updateServer(kind agentapi.Kind, original, action string, s agentapi.MCPServer) error {
	if kind == agentapi.KindCodex {
		x := &a.extensionSettings
		if x.busy {
			return errors.New("正在更新配置，请稍后重试")
		}
		fields := map[string]any{}
		if action == "add" || action == "edit" {
			if action == "add" && x.config.Config.MCP[s.Name] != nil {
				return errors.New("已有同名 MCP 服务器")
			}
			if s.URL != "" {
				fields["url"] = s.URL
			} else {
				fields["command"] = s.Command
				if len(s.Args) > 0 {
					fields["args"] = s.Args
				}
			}
			if action == "edit" {
				if _, err := replaceServerFields(x.config.userMCP()[original], fields); err != nil {
					return err
				}
			}
		}
		a.editMCP(s.Name, action, fields)
		return nil
	}
	prefs := a.preferences[kind]
	servers := slices.Clone(prefs.Servers)
	index := slices.IndexFunc(servers, func(old agentapi.MCPServer) bool { return old.Name == original })
	if action != "add" && index < 0 {
		return errors.New("服务器已移除")
	}
	if slices.ContainsFunc(servers, func(old agentapi.MCPServer) bool { return old.Name == s.Name && old.Name != original }) {
		return errors.New("已有同名 MCP 服务器")
	}
	switch action {
	case "add":
		servers = append(servers, s)
	case "remove":
		servers = slices.Delete(servers, index, index+1)
	case "toggle":
		servers[index].Disabled = !servers[index].Disabled
	case "edit":
		s.Disabled = servers[index].Disabled
		servers[index] = s
	default:
		return errors.New("未知操作")
	}
	prefs.Servers = servers
	a.preferences[kind] = prefs
	a.applyPreferences(kind)
	a.saveState()
	return nil
}

func (a *App) serverSettings(kind agentapi.Kind) {
	isCodex := kind == agentapi.KindCodex
	x := &a.extensionSettings
	busy := isCodex && x.busy
	if f := a.settingsForm; f != nil {
		title, action := "添加 MCP", "add"
		if f.original != "" {
			title, action = "编辑 MCP", "edit"
		}
		if f.remove {
			title, action = "删除 MCP", "remove"
		}
		a.settingsFormCard(kit.Wrench, title, f, func() {
			if f.remove {
				settingsHint("删除服务器「" + f.name + "」？")
			} else {
				if isCodex && f.original != "" {
					settingsHint("服务器名称 · " + f.name)
				} else {
					a.settingsInput("服务器名称", "例如 docs", &f.name)
				}
				a.settingsInput("地址或命令", "https://… 或可执行文件路径", &f.target)
				if !strings.Contains(f.target, "://") || f.detail != "" {
					a.settingsArea("命令参数", "每行一个参数，无需引号", &f.detail, 3)
				}
				settingsHint("本地命令将以当前用户身份执行。请仅添加可信服务，避免在参数中填写密钥。")
			}
		}, func() error {
			if f.remove {
				return a.updateServer(kind, f.original, action, agentapi.MCPServer{Name: f.original})
			}
			server, err := f.server()
			if err != nil {
				return err
			}
			return a.updateServer(kind, f.original, action, server)
		})
		return
	}
	settingsCard(kit.Wrench, "MCP 服务器", func() {
		kit.SecondaryButton("添加 MCP", a.action(func() { a.settingsForm = &settingsForm{} })).Disabled(busy)
	}, func() {
		switch kind {
		case agentapi.KindClaude:
			settingsHint("这里管理 Yaha Code 附加的服务。下次发送时加载，保留 Claude Code 原有配置。")
		case agentapi.KindDeepSeek:
			settingsHint("这里管理 Yaha Code 附加的服务。新建或重新连接 ACP 会话时加载。")
		default:
			settingsHint("修改 Codex 用户配置后自动重载。其他配置层的服务仅供查看。")
		}
		servers := a.preferences[kind].Servers
		if isCodex {
			servers = nil
			for _, name := range slices.Sorted(maps.Keys(x.config.Config.MCP)) {
				entry := x.config.Config.MCP[name]
				if owned := x.config.userMCP()[name]; owned != nil {
					entry = owned
				}
				cmd, _ := entry["command"].(string)
				endpoint, _ := entry["url"].(string)
				on, ok := entry["enabled"].(bool)
				var args []string
				if b, err := json.Marshal(entry["args"]); err == nil {
					_ = json.Unmarshal(b, &args)
				}
				servers = append(servers, agentapi.MCPServer{Name: name, Command: cmd, URL: endpoint, Args: args, Disabled: ok && !on})
			}
		}
		a.searchSettings(len(servers), "搜索 MCP", func() {
			shown := 0

			for _, s := range servers {
				if !a.matchesSettings(s.Name) {
					continue
				}
				shown++
				ui.Row().Key(s.Name).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(s.Name).Style(style.FontSize(design.SizeMD), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"))
					if isCodex && x.config.userMCP()[s.Name] == nil {
						settingsHint("由其他配置层管理")
						return
					}
					target, transport := s.Command, "stdio"
					if s.URL != "" {
						target, transport = s.URL, "HTTP"
					}
					kit.Tag(transport, design.Ink2, design.Field)
					a.extensionSwitch(s.Name+" 启用", !s.Disabled, busy, func(bool) { _ = a.updateServer(kind, s.Name, "toggle", s) })
					kit.QuietButton("编辑", a.action(func() {
						a.settingsForm = &settingsForm{original: s.Name, name: s.Name, target: target, detail: strings.Join(s.Args, "\n")}
					})).Label("编辑 MCP " + s.Name).Disabled(busy)
					kit.IconButton(kit.Trash, "删除 "+s.Name, a.action(func() {
						if isCodex {
							a.editMCP(s.Name, "remove", nil)
							return
						}
						a.settingsForm = &settingsForm{original: s.Name, name: s.Name, remove: true}
					})).Label("删除 " + s.Name).Disabled(busy)
				})
			}
			if shown == 0 && !busy {
				settingsHint("暂无匹配的服务器")
			}
		})
	})
}
