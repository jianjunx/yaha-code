package agent

import (
	"context"
	"strings"

	"github.com/egoist/mygo/style"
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

func (a *App) teamChip() {
	on := a.dshTeam == "on"
	tip, ink := "开启智能体团队协作", design.Ink3
	b := ui.ButtonBase().Style(style.Width(28), style.Height(28), style.NoShrink(true), style.Radius(design.RadiusControl), style.Cursor(style.CursorPointer)).AccessSelected(on)
	hoverSurface(b, style.Transparent, design.Hover, design.Hover2)

	if on {
		tip, ink = "关闭智能体团队协作", style.Hex("#000000")
		if design.DarkMode() {
			ink = style.Hex("#ffffff")
		}
	} else {
		b.Style(style.Hover(style.TextColor(design.Ink2)))
	}
	b.Style(style.TextColor(ink)).Label(tip).Tooltip(tip).Children(func() {
		ui.Icon(kit.Layers).Style(style.FontSize(16), ui.Animate(&ui.Transition{Animation: design.EaseOut, Colors: true}))
	})
	b.OnClick(a.action(func() { a.setDSHTeam(!on) }))
}

func (a *App) teamSettings() {
	settingsCard(kit.Layers, "智能体团队", nil, func() {
		a.settingsSwitch("开启智能体团队协作", "当前工作区", a.dshTeam == "on", a.setDSHTeam)
		settingsHint("开启后，主智能体可按需创建队友、分配任务并共享任务进度。并行工作会增加模型用量。")
		if a.dshTeam == "" {
			settingsHint("当前沿用 Harness 的会话设置。")
		} else {
			kit.QuietButton("恢复跟随 Harness", a.action(func() { a.dshTeam = ""; a.saveState() }))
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

func (a *App) harnessPluginSettings() {
	s := &a.dshPlugins

	if f := a.settingsForm; f != nil {
		title, action := "安装插件包", "install"
		if f.remove {
			title, action = "卸载插件包", "remove"
		}
		settingsCard(kit.Layers, title, func() {
			if s.busy {
				ui.Spinner().Style(style.Width(16), style.Height(16))
				return
			}
			kit.QuietButton("取消", a.action(func() { a.settingsForm = nil; s.err = "" }))
			kit.PrimaryButton("确认"+title, a.action(func() { a.runPlugin(action, f.name, false) })).Disabled(strings.TrimSpace(f.name) == "")
		}, func() {
			if f.remove {
				settingsHint("将从 Harness 的 ACP 配置中卸载 " + f.name)
			} else {
				if f.original != "" || s.busy {
					settingsHint(f.name)
				} else {
					a.settingsInput("npm 包名", "@scope/package 或 package@1.2.3", &f.name)
				}
				settingsHint("插件可在本机执行代码并访问文件。请核对包名和来源，仅安装可信的 Harness 插件包。")
			}
			if s.err != "" {
				settingsHint(s.err)
			}
		})
		return
	}
	title, other := "插件包", "内置工具"
	if s.tools {
		title, other = other, title
	}
	settingsCard(kit.Layers, title, func() {
		if s.busy {
			ui.Spinner().Style(style.Width(16), style.Height(16))
		}
		kit.IconButton(kit.Refresh, "刷新", a.action(func() { a.runPlugin("list", "", false) })).Disabled(s.busy)
		kit.QuietButton(other, a.action(func() { s.tools = !s.tools; a.settingsQuery = "" }))
		if !s.tools {
			kit.SecondaryButton("安装插件包", a.action(func() { a.settingsForm = &settingsForm{}; s.err = "" })).Disabled(s.busy)
		}
	}, func() {
		settingsHint("与 Harness 的 ACP 配置共享。修改将在当前任务结束后，下次发送时生效。")
		if s.err != "" {
			settingsHint(s.err)
		}
		a.searchSettings(len(s.entries), "搜索插件或工具", func() {
			count := 0

			for _, e := range s.entries {
				if e.Tool != s.tools || !a.matchesSettings(e.Title+" "+e.ID) {
					continue
				}
				count++
				ui.Row().Key(e.ID).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					name := e.Title
					if name == "" {
						name = e.ID
					}
					ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
						ui.Text(name).Style(style.SingleLine(true), style.Ellipsis("…"), style.FontSize(design.SizeMD), style.TextColor(design.Ink))
						if name != e.ID {
							ui.Text(e.ID).Style(style.SingleLine(true), style.Ellipsis("…"), style.FontSize(design.SizeSM), style.TextColor(design.Ink2))
						}
					})
					if e.Version != "" {
						settingsHint(e.Version)
					}
					if e.Removable {
						kit.IconButton(kit.Trash, "卸载", a.action(func() { a.settingsForm = &settingsForm{name: e.ID, remove: true}; s.err = "" })).Disabled(s.busy)
					}
					if e.Spec != "" {
						kit.SecondaryButton("安装", a.action(func() { a.settingsForm = &settingsForm{name: e.Spec, original: e.ID}; s.err = "" })).Disabled(s.busy || e.Locked)
					} else {
						a.extensionSwitch(name, e.Enabled, s.busy || e.Locked, func(on bool) { a.runPlugin("toggle", e.ID, on) })
					}
				})
			}
			if count == 0 && !s.busy && s.err == "" {
				settingsHint("没有匹配的" + title)
			}
		})
	})
}
