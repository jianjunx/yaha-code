package agent

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"my-codex/internal/deepseek"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

func (a *App) setDSHTeam(on bool) {
	a.dshTeam = "off"
	if on {
		a.dshTeam = "on"
	}
	a.saveState()
}

func (a *App) teamChip(c *ui.Context) {
	on := a.dshTeam == "on"
	tip, ink := "开启智能体团队协作", design.Ink3
	b := ui.ButtonBase(c).Size(28, 28).Shrink(0).Radius(design.RadiusControl).Cursor(ui.CursorPointer).AccessSelected(on)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	if on {
		tip, ink = "关闭智能体团队协作", ui.Hex("#000000")
		if design.DarkMode() {
			ink = ui.Hex("#ffffff")
		}
	} else if b.Hovered() {
		ink = design.Ink2
	}
	b.Label(tip).Tooltip(tip).Children(func() {
		ui.Icon(c, kit.Layers).FontSize(16).TextColor(ink).Transition(ui.ElementTransition{Colors: true, Animation: &design.EaseOut})
	})
	b.OnClick(func() { a.setDSHTeam(!on) })
}

func (a *App) teamSettings(c *ui.Context) {
	settingsCard(c, kit.Layers, "智能体团队", nil, func() {
		settingsSwitch(c, "开启智能体团队协作", "当前工作区", a.dshTeam == "on", a.setDSHTeam)
		settingsHint(c, "开启后，主智能体可按需创建队友、分配任务并共享任务进度。并行工作会增加模型用量。")
		if a.dshTeam == "" {
			settingsHint(c, "当前沿用 Harness 的会话设置。")
		} else {
			kit.QuietButton(c, "恢复跟随 Harness", func() { a.dshTeam = ""; a.saveState() })
		}
	})
}

type harnessPlugins struct {
	entries     []deepseek.Plugin
	busy, tools bool
	err         string
}

func (a *App) runPlugin(action, target string, enabled bool) {
	s := &a.dshPlugins
	if s.busy {
		return
	}
	path := a.backends[dshKind].BinaryPath()
	if path == "" {
		return
	}
	f := a.settingsForm
	if action == "list" {
		f = nil
	}
	s.busy = true
	s.err = ""
	req := deepseek.PluginRequest{Action: action, Target: strings.TrimSpace(target), Enabled: enabled}
	go func() {
		entries, err := deepseek.Plugins(context.Background(), path, req)
		a.update(func() {
			s.busy = false
			if entries != nil {
				s.entries = entries
			}
			if err != nil {
				s.err = err.Error()
				return
			}
			if f != nil && a.settingsForm == f {
				a.settingsForm = nil
				a.settingsQuery = ""
			}
		})
	}()
}

func (a *App) harnessPluginSettings(c *ui.Context) {
	s := &a.dshPlugins
	if f := a.settingsForm; f != nil {
		title, action := "安装插件包", "install"
		if f.remove {
			title, action = "卸载插件包", "remove"
		}
		settingsCard(c, kit.Layers, title, func() {
			if s.busy {
				ui.Spinner(c).Size(16, 16)
				return
			}
			kit.QuietButton(c, "取消", func() { a.settingsForm = nil; s.err = "" })
			kit.PrimaryButton(c, "确认"+title, func() { a.runPlugin(action, f.name, false) }).Disabled(strings.TrimSpace(f.name) == "")
		}, func() {
			if f.remove {
				settingsHint(c, "将从 Harness 的 ACP 配置中卸载 "+f.name)
			} else {
				if f.original != "" || s.busy {
					settingsHint(c, f.name)
				} else {
					settingsInput(c, "npm 包名", "@scope/package 或 package@1.2.3", &f.name)
				}
				settingsHint(c, "插件可在本机执行代码并访问文件。请核对包名和来源，仅安装可信的 Harness 插件包。")
			}
			if s.err != "" {
				settingsHint(c, s.err)
			}
		})
		return
	}
	title, other := "插件包", "内置工具"
	if s.tools {
		title, other = other, title
	}
	settingsCard(c, kit.Layers, title, func() {
		if s.busy {
			ui.Spinner(c).Size(16, 16)
		}
		kit.IconButton(c, kit.Refresh, "刷新", func() { a.runPlugin("list", "", false) }).Disabled(s.busy)
		kit.QuietButton(c, other, func() { s.tools = !s.tools; a.settingsQuery = "" })
		if !s.tools {
			kit.SecondaryButton(c, "安装插件包", func() { a.settingsForm = &settingsForm{}; s.err = "" }).Disabled(s.busy)
		}
	}, func() {
		settingsHint(c, "与 Harness 的 ACP 配置共享。修改将在当前任务结束后，下次发送时生效。")
		if s.err != "" {
			settingsHint(c, s.err)
		}
		a.searchSettings(c, len(s.entries), "搜索插件或工具")
		count := 0
		for _, e := range s.entries {
			if e.Tool != s.tools || !a.matchesSettings(e.Title+" "+e.ID) {
				continue
			}
			count++
			ui.Row(c).Key(e.ID).Gap(8).AlignItems(ui.Center).Children(func() {
				name := e.Title
				if name == "" {
					name = e.ID
				}
				ui.Column(c).Grow(1).Gap(3).Children(func() {
					ui.Text(c, name).SingleLine().Ellipsis("…").FontSize(design.SizeMD).TextColor(design.Ink)
					if name != e.ID {
						ui.Text(c, e.ID).SingleLine().Ellipsis("…").FontSize(design.SizeSM).TextColor(design.Ink2)
					}
				})
				if e.Version != "" {
					settingsHint(c, e.Version)
				}
				if e.Removable {
					kit.IconButton(c, kit.Trash, "卸载", func() { a.settingsForm = &settingsForm{name: e.ID, remove: true}; s.err = "" }).Disabled(s.busy)
				}
				if e.Spec != "" {
					kit.SecondaryButton(c, "安装", func() { a.settingsForm = &settingsForm{name: e.Spec, original: e.ID}; s.err = "" }).Disabled(s.busy || e.Locked)
				} else {
					extensionSwitch(c, name, e.Enabled, s.busy || e.Locked, func(on bool) { a.runPlugin("toggle", e.ID, on) })
				}
			})
		}
		if count == 0 && !s.busy && s.err == "" {
			settingsHint(c, "没有匹配的"+title)
		}
	})
}
