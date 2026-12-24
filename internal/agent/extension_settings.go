package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type extensionSettings struct {
	root                 string
	section              int
	busy, catalog        bool
	err, query           string
	name, endpoint, args string
	plugins              []settingsPlugin
	skills               []settingsSkill
	config               settingsConfig
}

type settingsPlugin struct {
	ID, Name, Marketplace, MarketplacePath string
	Installed, Enabled                     bool
	InstallPolicy, InstallPolicySource     string
}

type settingsSkill struct {
	Name, Path, Scope, PluginID string
	Enabled                     bool
}

type settingsConfig struct {
	Config struct {
		MCP map[string]map[string]any `json:"mcp_servers"`
	}
	Layers []struct {
		Name    struct{ Type, File, Profile string }
		Version string
		Config  struct {
			MCP map[string]map[string]any `json:"mcp_servers"`
		}
	}
}

func (a *App) selectSettingsTab(tab int) {
	a.settingsTab = tab
	switch tab {
	case 5:
		a.refreshHookSettings()
	case 6:
		a.refreshExtensions()
	}
}

func (a *App) refreshExtensions() { a.extensionJob(nil) }

func (a *App) extensionJob(change func(context.Context, *codex.Client) error) {
	x := &a.extensionSettings
	if x.busy {
		return
	}
	cli := a.codexClient()
	if cli == nil {
		x.err = "扩展与技能面板只支持 Codex"
		return
	}
	root, section, catalog := a.workdir(), x.section, x.catalog
	if x.root != root {
		x.plugins, x.skills, x.config = nil, nil, settingsConfig{}
	}
	x.root = root
	x.busy = true
	x.err = ""
	go func() {
		var result extensionSettings
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var err error
		if change != nil {
			err = change(ctx, cli)
		}
		readCtx, readCancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer readCancel()
		readErr := result.read(readCtx, cli, root, section, catalog)
		a.update(func() {
			if x.root != root || a.workdir() != root || x.section != section || x.catalog != catalog {
				return
			}
			x.busy = false
			if change != nil && err == nil {
				a.dollars.generation++
				a.dollars.loaded, a.dollars.failed, a.dollars.loading = time.Time{}, false, 0
			}
			if readErr == nil {
				x.plugins, x.skills, x.config = result.plugins, result.skills, result.config
			}
			if err == nil {
				err = readErr
			}
			if err != nil {
				x.err = settingsError(err)
			}
		})
	}()
}

func (x *extensionSettings) read(ctx context.Context, cli *codex.Client, root string, section int, catalog bool) error {
	switch section {
	case 0:
		var res struct {
			Marketplaces []struct {
				Name, Path string
				Plugins    []settingsPlugin
			}
		}
		method := "plugin/installed"
		if catalog {
			method = "plugin/list"
		}
		if err := cli.Call(ctx, method, map[string]any{"cwds": []string{root}}, &res); err != nil {
			return err
		}
		for _, market := range res.Marketplaces {
			for _, plugin := range market.Plugins {
				if !plugin.userInstalledSource() {
					continue
				}
				plugin.Marketplace, plugin.MarketplacePath = market.Name, market.Path
				x.plugins = append(x.plugins, plugin)
			}
		}
	case 1:
		return cli.Call(ctx, "config/read", map[string]any{"cwd": root, "includeLayers": true}, &x.config)
	case 2:
		var res struct {
			Data []struct{ Skills []settingsSkill }
		}
		if err := cli.Call(ctx, "skills/list", map[string]any{"cwds": []string{root}, "forceReload": true}, &res); err != nil {
			return err
		}
		var plugins extensionSettings
		if err := plugins.read(ctx, cli, root, 0, false); err != nil {
			return err
		}
		for _, group := range res.Data {
			for _, skill := range group.Skills {
				if skill.Scope == "system" || skill.Scope == "admin" || builtinPlugin(skill.PluginID) || (skill.PluginID != "" && !slices.ContainsFunc(plugins.plugins, func(p settingsPlugin) bool { return p.ID == skill.PluginID && p.Installed })) {
					continue
				}
				x.skills = append(x.skills, skill)
			}
		}
	}
	return nil
}

func (a *App) extensionsPage(c *ui.Context) {
	if a.agent == agentapi.KindDeepSeek {
		ui.Text(c, "请在 DeepSeek Harness 的 acp 配置中管理扩展。").FontSize(12).TextColor(design.Ink2)
		return
	}
	// Claude Code keeps its own plugins, MCP servers and skills: there is no
	// Codex config API to drive, so this page reports the session instead.
	if a.claudeSession() {
		a.claudeExtensions(c)
		return
	}
	x := &a.extensionSettings
	ui.Row(c).Gap(6).Children(func() {
		for i, label := range []string{"插件", "MCP", "技能"} {
			kit.QuietButton(c, label, func() {
				if !x.busy && i != x.section {
					x.section = i
					x.query = ""
					a.refreshExtensions()
				}
			}).AccessSelected(x.section == i)
		}
		ui.Spacer(c).Grow(1)
		kit.QuietButton(c, "刷新", a.refreshExtensions)
	})
	if x.busy {
		ui.Text(c, "正在处理…").TextColor(design.Muted)
	}
	if x.err != "" {
		ui.Text(c, x.err).TextColor(design.Red).Selectable()
	}
	if x.root != a.workdir() {
		return
	}
	switch x.section {
	case 0:
		a.pluginSettings(c)
	case 1:
		a.mcpSettings(c)
	case 2:
		a.skillSettings(c)
	}
}

func (p settingsPlugin) userInstalledSource() bool {
	return !builtinPlugin(p.ID) && p.InstallPolicy != "INSTALLED_BY_DEFAULT" && p.InstallPolicySource != "IMPLICIT_CANONICAL_APP"
}

func builtinPlugin(id string) bool {
	_, market, _ := strings.Cut(id, "@")
	return market == "openai-bundled" || market == "openai-bundled-alpha" || market == "openai-primary-runtime"
}

func extensionSwitch(c *ui.Context, label string, on, busy bool, change func(bool)) ui.Element {
	return ui.Switch(c, &on).Label(label).Tooltip(label).Disabled(busy).OnClick(func() { change(on) })
}

func (a *App) pluginSettings(c *ui.Context) {
	x := &a.extensionSettings
	settingsCard(c, kit.Layers, "插件", func() {
		label := "添加插件"
		if x.catalog {
			label = "已安装"
		}
		kit.QuietButton(c, label, func() {
			if !x.busy {
				x.catalog = !x.catalog
				x.query = ""
				a.refreshExtensions()
			}
		})
	}, func() {
		if x.catalog {
			ui.TextInput(c, &x.query).Placeholder("搜索插件")
		}
		for _, p := range x.plugins {
			if p.Installed == x.catalog || p.ID == "" || !strings.Contains(strings.ToLower(p.Name), strings.ToLower(x.query)) {
				continue
			}
			ui.Row(c).Key(p.ID).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.Name+" · "+p.Marketplace).Grow(1).SingleLine().Ellipsis("…")
				if p.Installed {
					extensionSwitch(c, p.Name+" 启用", p.Enabled, x.busy, func(enabled bool) {
						a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
							return writeSettings(ctx, cli, "plugins", map[string]any{p.ID: map[string]bool{"enabled": enabled}}, "upsert", "", "")
						})
					})
					kit.IconButton(c, kit.Trash, "卸载 "+p.Name, func() {
						a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
							confirmed, err := confirmExtensionRemoval("卸载插件", p.Name, "卸载")
							if err != nil || !confirmed {
								return err
							}
							return cli.Call(ctx, "plugin/uninstall", map[string]any{"pluginId": p.ID}, nil)
						})
					}).Label("卸载 " + p.Name).Disabled(x.busy)
				} else {
					kit.QuietButton(c, "安装", func() {
						a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
							params := map[string]any{"pluginName": p.Name}
							if p.MarketplacePath != "" {
								params["marketplacePath"] = p.MarketplacePath
							} else {
								params["remoteMarketplaceName"] = p.Marketplace
							}
							return cli.Call(ctx, "plugin/install", params, nil)
						})
					})
				}
			})
		}
	})
}

func writeSettings(ctx context.Context, cli *codex.Client, key string, value any, strategy, path, version string) error {
	params := map[string]any{"edits": []map[string]any{{"keyPath": key, "value": value, "mergeStrategy": strategy}}, "reloadUserConfig": true}
	if path != "" {
		params["filePath"] = path
	}
	if version != "" {
		params["expectedVersion"] = version
	}
	return cli.Call(ctx, "config/batchWrite", params, nil)
}

func (a *App) mcpSettings(c *ui.Context) {
	x := &a.extensionSettings
	settingsCard(c, kit.Wrench, "MCP 服务器", nil, func() {
		for _, name := range slices.Sorted(maps.Keys(x.config.Config.MCP)) {
			entry := x.config.Config.MCP[name]
			enabled, configured := entry["enabled"].(bool)
			active := !configured || enabled
			ui.Row(c).Key(name).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).Grow(1).SingleLine().Ellipsis("…")
				if _, ok := x.config.userMCP()[name]; ok {
					extensionSwitch(c, name+" 启用", active, x.busy, func(bool) { a.editMCP(name, "toggle", nil) })
					kit.IconButton(c, kit.Trash, "删除 "+name, func() { a.editMCP(name, "remove", nil) }).Label("删除 " + name).Disabled(x.busy)
				} else {
					ui.Text(c, "由其他配置层管理").TextColor(design.Muted).FontSize(11)
				}
			})
		}
		kit.Hairline(c)
		ui.TextInput(c, &x.name).Placeholder("服务器名称")
		ui.TextInput(c, &x.endpoint).Placeholder("HTTP(S) URL 或可执行文件")
		if !strings.HasPrefix(strings.TrimSpace(x.endpoint), "http://") && !strings.HasPrefix(strings.TrimSpace(x.endpoint), "https://") {
			ui.TextAreaBase(c, &x.args).Lines(2, 5).Placeholder("命令参数，每行一个（可选）")
		}
		kit.QuietButton(c, "添加 MCP", func() {
			name, endpoint := strings.TrimSpace(x.name), strings.TrimSpace(x.endpoint)
			if name == "" || endpoint == "" {
				x.err = "请输入服务器名称和 URL 或可执行文件"
				return
			}
			entry := map[string]any{}
			if strings.HasPrefix(endpoint, "https://") || strings.HasPrefix(endpoint, "http://") {
				if strings.TrimSpace(x.args) != "" {
					x.err = "HTTP 服务器无需填写命令参数"
					return
				}
				entry["url"] = endpoint
			} else {
				entry["command"] = endpoint
				if strings.TrimSpace(x.args) != "" {
					entry["args"] = strings.Split(strings.ReplaceAll(strings.TrimSuffix(x.args, "\n"), "\r\n", "\n"), "\n")
				}
			}
			a.editMCP(name, "add", entry)
		})
	})
}

func (cfg settingsConfig) userMCP() map[string]map[string]any {
	for _, layer := range cfg.Layers {
		if layer.Name.Type == "user" && layer.Name.Profile == "" {
			return layer.Config.MCP
		}
	}
	return nil
}

func (a *App) editMCP(name, action string, entry map[string]any) {
	root := a.workdir()
	a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
		if action == "remove" {
			confirmed, err := confirmExtensionRemoval("删除 MCP 服务器", name, "删除")
			if err != nil || !confirmed {
				return err
			}
		}
		var cfg settingsConfig
		if err := cli.Call(ctx, "config/read", map[string]any{"cwd": root, "includeLayers": true}, &cfg); err != nil {
			return err
		}
		for _, layer := range cfg.Layers {
			if layer.Name.Type != "user" || layer.Name.Profile != "" {
				continue
			}
			servers := layer.Config.MCP
			if servers == nil {
				servers = make(map[string]map[string]any)
			}
			current, exists := servers[name]
			switch action {
			case "add":
				if _, ok := cfg.Config.MCP[name]; ok {
					return errors.New("已有同名 MCP 服务器")
				}
				servers[name] = entry
			case "remove":
				if !exists {
					return errors.New("服务器已从用户配置移除")
				}
				delete(servers, name)
			case "toggle":
				if !exists {
					return errors.New("服务器已从用户配置移除")
				}
				enabled, ok := current["enabled"].(bool)
				current["enabled"] = ok && !enabled
			}
			if err := writeSettings(ctx, cli, "mcp_servers", servers, "replace", layer.Name.File, layer.Version); err != nil {
				return err
			}
			if err := cli.Call(ctx, "config/mcpServer/reload", nil, nil); err != nil {
				return fmt.Errorf("配置已保存，重新加载 MCP 失败：%w", err)
			}
			return nil
		}
		return errors.New("未找到用户配置层")
	})
}

func (a *App) skillSettings(c *ui.Context) {
	x := &a.extensionSettings
	settingsCard(c, kit.Book, "技能", func() {
		kit.QuietButton(c, "添加全局技能", func() { a.importSkill(true) })
		kit.QuietButton(c, "添加项目技能", func() { a.importSkill(false) })
	}, func() {
		for _, skill := range x.skills {
			ui.Row(c).Key(skill.Path).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, skill.Name).Grow(1).SingleLine().Ellipsis("…").Tooltip(skill.Path)
				extensionSwitch(c, skill.Name+" 启用", skill.Enabled, x.busy, func(enabled bool) {
					a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
						return cli.Call(ctx, "skills/config/write", map[string]any{"path": skill.Path, "enabled": enabled}, nil)
					})
				})
				if folder := removableSkill(x.root, skill); folder != "" {
					kit.IconButton(c, kit.Trash, "删除 "+skill.Name, func() {
						a.extensionJob(func(_ context.Context, _ *codex.Client) error {
							return trashSkill(folder)
						})
					}).Label("删除 " + skill.Name).Disabled(x.busy)
				}
			})
		}
	})
}

func removableSkill(root string, skill settingsSkill) string {
	if skill.PluginID != "" || filepath.Base(skill.Path) != "SKILL.md" {
		return ""
	}
	folder := filepath.Dir(skill.Path)
	home, _ := os.UserHomeDir()
	for _, base := range []string{filepath.Join(root, ".agents", "skills"), filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".codex", "skills")} {
		if filepath.Dir(folder) == base && !strings.HasPrefix(filepath.Base(folder), ".") {
			return folder
		}
	}
	return ""
}

func confirmExtensionRemoval(title, name, action string) (bool, error) {
	reply, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: title, Message: action + " " + name + "？", Buttons: []string{"取消", action}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}})
	return reply.Button == 1, err
}

func trashSkill(folder string) error {
	reply, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: "删除技能", Message: "将 " + filepath.Base(folder) + " 移到废纸篓？", Buttons: []string{"取消", "移到废纸篓"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}})
	if err != nil || reply.Button != 1 {
		return err
	}
	return workspace.Trash(folder)
}

func (a *App) importSkill(global bool) {
	root := a.workdir()
	targetBase := root
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			a.extensionSettings.err = err.Error()
			return
		}
		targetBase = home
	}
	a.extensionJob(func(_ context.Context, _ *codex.Client) error {
		folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择包含 SKILL.md 的技能目录", Directory: true, DefaultPath: root})
		if err != nil || len(folders) == 0 {
			return err
		}
		source, err := filepath.EvalSymlinks(folders[0])
		if err != nil {
			return err
		}
		if info, err := os.Stat(filepath.Join(source, "SKILL.md")); err != nil || !info.Mode().IsRegular() {
			return errors.New("所选目录必须包含 SKILL.md")
		}
		targetRoot := filepath.Join(targetBase, ".agents", "skills")
		if err := os.MkdirAll(targetRoot, 0755); err != nil {
			return err
		}
		resolvedRoot, err := filepath.EvalSymlinks(targetRoot)
		if err != nil {
			return err
		}
		if rel, err := filepath.Rel(source, resolvedRoot); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("请单独选择技能目录")
		}
		target := filepath.Join(resolvedRoot, filepath.Base(source))
		if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("目标技能目录已存在或无法访问")
		}
		temp, err := os.MkdirTemp(targetRoot, ".import-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(temp)
		if err := os.CopyFS(temp, os.DirFS(source)); err != nil {
			return err
		}
		if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
			return errors.New("目标技能目录已存在或无法访问")
		}
		return os.Rename(temp, target)
	})
}
