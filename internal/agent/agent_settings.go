package agent

import (
	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sectionModels = iota
	sectionConnection
	sectionPermissions
	sectionHooks
	sectionPlugins
	sectionMCP
	sectionSkills
	sectionClaudeExtensions
	sectionTeam
)

func (a *App) selectAgentSection(section int) {
	if a.settingsSection == section {
		return
	}
	kind := a.settingsEngine(a.settingsTab)
	switch section {
	case sectionModels:
		if kind == dshKind {
			a.loadProviders()
		}
	case sectionHooks:
		a.refreshHookSettings()
	case sectionPlugins, sectionMCP, sectionSkills:
		if kind != agentapi.KindCodex {
			if kind == dshKind && section == sectionPlugins {
				a.runPlugin("list", "", false)
			}
			if section == sectionSkills {
				a.loadLocalSkills(kind)
			}
			break
		}
		x := &a.extensionSettings
		if x.busy && x.section != section-sectionPlugins {
			return
		}
		if x.section != section-sectionPlugins {
			x.section, x.query = section-sectionPlugins, ""
		}
		a.refreshExtensions()
	}
	a.settingsSection = section
	a.settingsForm, a.settingsQuery = nil, ""
}

func (a *App) agentSettingsTabs(kind agentapi.Kind, pages *region) {
	ui.Row().Style(s.Padding(0, 20, 10, 20), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		tab := func(section int, name string) {
			active := a.settingsSection == section
			b := ui.ButtonBase().Key(section).Style(s.Height(30), s.Padding(0, 11, 0, 11), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer)).Label(name).AccessSelected(active)
			if kind == agentapi.KindCodex && section >= sectionPlugins && section <= sectionSkills && a.extensionSettings.busy && section-sectionPlugins != a.extensionSettings.section {
				b.Disabled(true)
			}
			ink := design.Ink2
			if active {
				ink = design.Ink

				b.Style(s.Background(design.AccentTint))
			} else {
				hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
			}
			b.Children(func() {
				ui.Text(name).Style(s.FontSize(design.SizeMD), s.FontWeight(500), s.TextColor(ink))
			})
			b.OnClick(pages.action(func() { a.selectAgentSection(section) }))
		}
		tab(sectionModels, "模型")
		tab(sectionPermissions, "权限")
		tab(sectionSkills, "Skills")
		tab(sectionMCP, "MCP")
		if kind == agentapi.KindCodex {
			tab(sectionHooks, "钩子")
			tab(sectionPlugins, "插件")
		} else if kind == agentapi.KindClaude {
			tab(sectionClaudeExtensions, "扩展")
		} else if kind == dshKind {
			tab(sectionPlugins, "插件")
			tab(sectionTeam, "协作")
		}
		tab(sectionConnection, "连接")

		if a.settingsSection >= sectionPlugins && a.settingsSection <= sectionSkills && a.settingsForm == nil && (kind == agentapi.KindCodex || a.settingsSection == sectionSkills) {
			ui.Spacer().Style(s.Grow(1))
			kit.IconButton(kit.Refresh, "刷新", a.action(func() {
				if kind == agentapi.KindCodex {
					a.refreshExtensions()
				} else {
					a.loadLocalSkills(kind)
				}
			})).Label("刷新").Disabled(kind == agentapi.KindCodex && a.extensionSettings.busy)
		}
	})
}

func (a *App) agentSettings(kind agentapi.Kind) {
	switch a.settingsSection {
	case sectionPermissions:
		a.agentPermissionSettings(kind)
		return
	case sectionHooks:
		a.hookSettings()
		return
	case sectionTeam:
		a.teamSettings()
		return
	case sectionPlugins, sectionMCP, sectionSkills:
		if kind == dshKind && a.settingsSection == sectionPlugins {
			a.harnessPluginSettings()
		} else if kind == agentapi.KindCodex {
			a.extensionsPage()
		} else if a.settingsSection == sectionSkills {
			a.localSkillSettings(kind)
		} else {
			a.serverSettings(kind)
		}
		return
	case sectionClaudeExtensions:
		a.claudeExtensions()
		return
	}

	info := a.engineInfos[kind]
	if kind == a.agent {
		info.models, info.account, info.signedIn = a.models, a.account, a.signedIn
	} else if kind == agentapi.KindDeepSeek {
		// ACP options belong to the session that announced them.
		info.models = nil
	}
	if a.settingsSection == sectionModels {
		if kind == dshKind {
			a.providerPage(info.models)
		} else {
			a.modelSettings(kind, info)
		}
		return
	}
	path := a.backends[kind].BinaryPath()
	settingsCard(kit.Terminal, "连接信息", nil, func() {
		ui.Text(agentLabel(kind)+" 已连接").Style(s.FontSize(design.SizeMD), s.TextColor(design.Ink))

		if info.signedIn {
			name := info.account.Email
			if name == "" {
				name = "已登录"
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(kit.CircleDot).Style(s.FontSize(12), s.TextColor(design.Green))
				ui.Text(name).Style(s.FontSize(design.SizeMD), s.TextColor(design.Ink))
				if plan := info.account.PlanType; plan != "" {
					kit.Tag(plan, design.Ink2, design.Field)
				}
			})
		}

		if path != "" {
			ui.Text(path).Style(s.Font(design.Mono), s.FontSize(design.SizeSM), s.TextColor(design.Ink2)).Selectable()
		}
	})
	settingsCard(kit.Sparkle, "对话输入", nil, func() {
		hint := "使用原生预测，可能计入用量"
		switch kind {
		case agentapi.KindCodex:
			hint = "不支持原生预测时，向当前模型额外发送本轮对话片段，消耗额度"
		case dshKind:
			hint = "向当前模型额外发送本轮对话片段，消耗额度"
		}
		a.settingsSwitch("预测下一条输入", hint, a.preferences[kind].SuggestionsEnabled(kind), func(on bool) {
			prefs := a.preferences[kind]
			prefs.PromptSuggestions = &on
			a.preferences[kind] = prefs
			a.applyPreferences(kind)
			if !on && a.prediction != nil && a.prediction.kind == kind {
				a.dismissPrediction()
			}
			a.saveState()
		})
		ui.Text("回复结束后在空输入框中显示建议，按 Tab 填入，按 Esc 忽略。").Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
	})
}

func (a *App) agentPermissionSettings(kind agentapi.Kind) {
	settingsCard(kit.ShieldCheck, "权限", nil, func() {
		if kind == agentapi.KindDeepSeek {
			settingsHint("当前项目的默认权限")
			ui.Column().Style(s.Gap(2)).Children(func() {
				for _, mode := range dshPermissions {
					a.settingsRadio(mode.label, mode.hint, a.dshMode == mode.value, func() { a.selectDSHPermission(mode.value) })
				}
			})
			kit.Hairline()
			settingsHint("下次发送时生效。已在执行的任务继续使用原权限。")
			return
		}
		// Claude Code's modes do not split into a policy and a sandbox,
		// so its card is one list of the modes the CLI actually has.
		if kind == agentapi.KindClaude {
			ui.Column().Style(s.Gap(2)).Children(func() {
				for _, mode := range claudeModes {
					mode := mode
					a.settingsRadio(mode.label, mode.hint, a.claudeMode == mode.value, func() {
						a.claudeMode = mode.value
						a.saveState()
					})
				}
			})
			return
		}
		ui.Text("审批策略").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(design.Ink2))
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, mode := range approvalModes {
				mode := mode
				a.settingsRadio(mode.label, mode.hint, a.approvalPolicy == mode.value, func() {
					a.approvalPolicy = mode.value
					a.saveState()
				})
			}
		})
		ui.Text("沙盒").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(design.Ink2), s.Margin(6, 0, 0, 0))
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, mode := range sandboxModes {
				mode := mode
				a.settingsRadio(mode.label, mode.hint, a.sandbox == mode.value, func() {
					a.sandbox = mode.value
					a.saveState()
				})
			}
		})
	})
}
