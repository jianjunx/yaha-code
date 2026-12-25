package agent

import (
	"path/filepath"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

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

func (a *App) agentSettingsHeader(c *ui.Context, kind agentapi.Kind) {
	ui.Column(c).Padding(16, 20, 0, 20).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, engineIcon(kind)).FontSize(19).TextColor(design.Ink)
			ui.Text(c, agentLabel(kind)).FontSize(design.SizeLG).FontWeight(600).TextColor(design.Ink)
			ui.Spacer(c).Grow(1)
			ui.Icon(c, kit.Folder).FontSize(13).TextColor(design.Ink2)
			ui.Text(c, filepath.Base(a.workdir())).SingleLine().Ellipsis("…").MaxWidth(200).
				FontSize(design.SizeSM).TextColor(design.Ink2).Tooltip(a.workdir())
		})
		ui.Row(c).Gap(4).Children(func() {
			tab := func(section int, name string) {
				active := a.settingsSection == section
				b := ui.ButtonBase(c).Key(section).Height(30).PaddingX(11).Radius(design.RadiusControl).
					Label(name).AccessSelected(active).Cursor(ui.CursorPointer)
				if kind == agentapi.KindCodex && section >= sectionPlugins && section <= sectionSkills && a.extensionSettings.busy && section-sectionPlugins != a.extensionSettings.section {
					b.Disabled(true)
				}
				ink := design.Ink2
				if active {
					ink = design.Ink
					b.Background(design.AccentTint)
				} else {
					hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
				}
				b.Children(func() {
					ui.Text(c, name).FontSize(design.SizeMD).FontWeight(500).TextColor(ink)
				})
				b.OnClick(func() { a.selectAgentSection(section) })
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
				ui.Spacer(c).Grow(1)
				kit.IconButton(c, kit.Refresh, "刷新", func() {
					if kind == agentapi.KindCodex {
						a.refreshExtensions()
					} else {
						a.loadLocalSkills(kind)
					}
				}).Label("刷新").Disabled(kind == agentapi.KindCodex && a.extensionSettings.busy)
			}
		})
	})
}

func (a *App) agentSettings(c *ui.Context, kind agentapi.Kind) {
	switch a.settingsSection {
	case sectionPermissions:
		a.agentPermissionSettings(c, kind)
		return
	case sectionHooks:
		a.hookSettings(c)
		return
	case sectionTeam:
		a.teamSettings(c)
		return
	case sectionPlugins, sectionMCP, sectionSkills:
		if kind == dshKind && a.settingsSection == sectionPlugins {
			a.harnessPluginSettings(c)
		} else if kind == agentapi.KindCodex {
			a.extensionsPage(c)
		} else if a.settingsSection == sectionSkills {
			a.localSkillSettings(c, kind)
		} else {
			a.serverSettings(c, kind)
		}
		return
	case sectionClaudeExtensions:
		a.claudeExtensions(c)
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
			a.providerPage(c, info.models)
		} else {
			a.modelSettings(c, kind, info)
		}
		return
	}
	path := a.backends[kind].BinaryPath()
	settingsCard(c, kit.Terminal, "连接信息", nil, func() {
		ui.Text(c, agentLabel(kind)+" 已连接").FontSize(design.SizeMD).TextColor(design.Ink)

		if info.signedIn {
			name := info.account.Email
			if name == "" {
				name = "已登录"
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, kit.CircleDot).FontSize(12).TextColor(design.Green)
				ui.Text(c, name).FontSize(design.SizeMD).TextColor(design.Ink)
				if plan := info.account.PlanType; plan != "" {
					kit.Tag(c, plan, design.Ink2, design.Field)
				}
			})
		}
		if path != "" {
			ui.Text(c, path).Font(design.Mono).FontSize(design.SizeSM).TextColor(design.Ink2).Selectable()
		}
	})
}

func (a *App) agentPermissionSettings(c *ui.Context, kind agentapi.Kind) {
	settingsCard(c, kit.Corner, "权限", nil, func() {
		if kind == agentapi.KindDeepSeek {
			settingsHint(c, "当前项目的默认权限")
			ui.Column(c).Gap(2).Children(func() {
				for _, mode := range dshPermissions {
					settingsRadio(c, mode.label, mode.hint, a.dshMode == mode.value, func() { a.selectDSHPermission(mode.value) })
				}
			})
			kit.Hairline(c)
			settingsHint(c, "下次发送时生效。已在执行的任务继续使用原权限。")
			return
		}
		// Claude Code's modes do not split into a policy and a sandbox,
		// so its card is one list of the modes the CLI actually has.
		if kind == agentapi.KindClaude {
			ui.Column(c).Gap(2).Children(func() {
				for _, mode := range claudeModes {
					mode := mode
					settingsRadio(c, mode.label, mode.hint, a.claudeMode == mode.value, func() {
						a.claudeMode = mode.value
						a.saveState()
					})
				}
			})
			return
		}
		ui.Text(c, "审批策略").FontSize(11.5).FontWeight(600).TextColor(design.Ink2)
		ui.Column(c).Gap(2).Children(func() {
			for _, mode := range approvalModes {
				mode := mode
				settingsRadio(c, mode.label, mode.hint, a.approvalPolicy == mode.value, func() {
					a.approvalPolicy = mode.value
					a.saveState()
				})
			}
		})
		ui.Text(c, "沙盒").FontSize(11.5).FontWeight(600).TextColor(design.Ink2).
			Margin(6, 0, 0, 0)
		ui.Column(c).Gap(2).Children(func() {
			for _, mode := range sandboxModes {
				mode := mode
				settingsRadio(c, mode.label, mode.hint, a.sandbox == mode.value, func() {
					a.sandbox = mode.value
					a.saveState()
				})
			}
		})
	})
}
