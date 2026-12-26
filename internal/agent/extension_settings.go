package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type extensionSettings struct {
	root          string
	section       int
	busy, catalog bool
	err, query    string
	plugins       []settingsPlugin
	skills        []settingsSkill
	config        settingsConfig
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

func (a *App) refreshExtensions() { a.extensionJob(nil) }

func (a *App) extensionJob(change func(context.Context, *codex.Client) error) {
	x := &a.extensionSettings
	if x.busy {
		return
	}
	cli := a.settingsCodexClient()
	if cli == nil {
		x.err = "Codex 尚未连接"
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

func (a *App) extensionsPage() {
	x := &a.extensionSettings

	if x.busy {
		ui.Text("正在处理…").Style(s.TextColor(design.Muted))
	}

	if x.err != "" {
		ui.Text(x.err).Style(s.TextColor(design.RedInk)).Selectable()
	}
	if x.root != a.workdir() {
		return
	}
	switch x.section {
	case 0:
		a.pluginSettings()
	case 1:
		a.serverSettings(agentapi.KindCodex)
	case 2:
		a.skillList(agentapi.KindCodex, x.skills, x.busy)
	}
}

func (p settingsPlugin) userInstalledSource() bool {
	return !builtinPlugin(p.ID) && p.InstallPolicy != "INSTALLED_BY_DEFAULT" && p.InstallPolicySource != "IMPLICIT_CANONICAL_APP"
}

func builtinPlugin(id string) bool {
	_, market, _ := strings.Cut(id, "@")
	return market == "openai-bundled" || market == "openai-bundled-alpha" || market == "openai-primary-runtime"
}

func (a *App) extensionSwitch(label string, on, busy bool, change func(bool)) ui.Element {
	enabled := ui.NewSignal(on)
	return ui.Switch(enabled, "").Label(label).Tooltip(label).Disabled(busy).OnChange(a.action(func() { change(enabled.Peek()) }))
}

func (a *App) pluginSettings() {
	x := &a.extensionSettings
	settingsCard(kit.Layers, "插件", func() {
		label := "添加插件"
		if x.catalog {
			label = "已安装"
		}
		kit.QuietButton(label, a.action(func() {
			if !x.busy {
				x.catalog = !x.catalog
				x.query = ""
				a.refreshExtensions()
			}
		}))
	}, func() {
		query := a.inputSignal(&x.query)
		if x.catalog {
			ui.TextInput(query).Placeholder("搜索插件")
		}

		ui.Dynamic(func() {
			x.query = query.Get()
			for _, p := range x.plugins {
				if p.Installed == x.catalog || p.ID == "" || !strings.Contains(strings.ToLower(p.Name), strings.ToLower(x.query)) {
					continue
				}
				ui.Row().Key(p.ID).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(p.Name+" · "+p.Marketplace).Style(s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
					if p.Installed {
						a.extensionSwitch(p.Name+" 启用", p.Enabled, x.busy, func(enabled bool) {
							a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
								return writeSettings(ctx, cli, "plugins", map[string]any{p.ID: map[string]bool{"enabled": enabled}}, "upsert", "", "")
							})
						})
						kit.IconButton(kit.Trash, "卸载 "+p.Name, a.action(func() {
							a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
								confirmed, err := confirmExtensionRemoval("卸载插件", p.Name, "卸载")
								if err != nil || !confirmed {
									return err
								}
								return cli.Call(ctx, "plugin/uninstall", map[string]any{"pluginId": p.ID}, nil)
							})
						})).Label("卸载 " + p.Name).Disabled(x.busy)
					} else {
						kit.QuietButton("安装", a.action(func() {
							a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
								params := map[string]any{"pluginName": p.Name}
								if p.MarketplacePath != "" {
									params["marketplacePath"] = p.MarketplacePath
								} else {
									params["remoteMarketplaceName"] = p.Marketplace
								}
								return cli.Call(ctx, "plugin/install", params, nil)
							})
						}))
					}
				})
			}
		})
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

func (cfg settingsConfig) userMCP() map[string]map[string]any {
	for _, layer := range cfg.Layers {
		if layer.Name.Type == "user" && layer.Name.Profile == "" {
			return layer.Config.MCP
		}
	}
	return nil
}

func (a *App) editMCP(name, action string, entry map[string]any) {
	expected := a.extensionSettings.config.userMCP()[name]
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
			if action != "add" && !reflect.DeepEqual(expected, current) {
				return errors.New("配置已更改，请刷新后重试")
			}
			switch action {
			case "edit":
				updated, err := replaceServerFields(current, entry)
				if err != nil {
					return err
				}
				servers[name] = updated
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

func removableSkill(kind agentapi.Kind, root string, skill settingsSkill) string {
	if skill.PluginID != "" || filepath.Base(skill.Path) != "SKILL.md" {
		return ""
	}
	folder := filepath.Dir(skill.Path)
	bases := []string{skillRoot(kind, root, false), skillRoot(kind, root, true)}
	if kind == agentapi.KindCodex {
		home, _ := os.UserHomeDir()
		if home != "" {
			bases = append(bases, filepath.Join(home, ".codex", "skills"))
		}
		if dir := os.Getenv("CODEX_HOME"); filepath.IsAbs(dir) {
			bases = append(bases, filepath.Join(dir, "skills"))
		}
	}
	for _, base := range bases {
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

func importSkill(root, targetRoot string) error {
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
	if err := checkSkillPath(targetRoot); err != nil {
		return err
	}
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
}
