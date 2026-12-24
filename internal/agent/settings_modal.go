package agent

import (
	"path/filepath"
	"runtime"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

// appVersion is the release this binary was built from, the one mygo.json
// carries. It is read by hand rather than at build time: the app has no
// stamping step, and a number that drifts is worse than a plain one.
const appVersion = "0.1.0"

// settingsCat is one page of the settings sheet: a nav entry and what it
// draws.
type settingsCat struct {
	label string
	icon  *ui.SVG
}

var settingsCats = []settingsCat{
	{"外观", kit.CircleHalf},
	{"编辑器", kit.FileCode},
	{"智能体", kit.CPU},
	{"工作区", kit.Folder},
	{"关于", kit.Book},
	{"钩子", kit.Wrench},
	{"插件", kit.Layers},
}

// autoSaveModes are the choices of the editor's auto-save, in the order
// the sheet shows them.
var autoSaveModes = []struct{ value, label, hint string }{
	{"off", "关闭", shortcutLabel("只按 ⌘S 保存")},
	{"focus", "失焦时", "编辑器失去键盘时写回"},
	{"delay", "定时", "停止打字一段时间后写回"},
}

// autoSaveDelays are the waits the timed mode offers, in milliseconds.
var autoSaveDelays = []struct {
	ms    int
	label string
}{
	{1000, "1 秒"},
	{3000, "3 秒"},
	{10000, "10 秒"},
}

func autoSaveLabel(v string) string {
	for _, m := range autoSaveModes {
		if m.value == v {
			return m.label
		}
	}
	return "关闭"
}

func normalizeAutoSave(v string) string {
	for _, m := range autoSaveModes {
		if m.value == v {
			return v
		}
	}
	return "off"
}

func normalizeAutoSaveDelay(ms int) int {
	for _, d := range autoSaveDelays {
		if d.ms == ms {
			return ms
		}
	}
	return 3000
}

// openSettings shows the sheet on a page of it, the way ⌘, does with the
// page the gear's menu last named.
func (a *App) openSettings(cat int) {
	if cat < 0 || cat >= len(settingsCats) {
		cat = 0
	}
	a.settingsOpen = true
	a.selectSettingsTab(cat)
}

// toggleSettings is ⌘, and the menu's 设置…: the sheet opens from
// anywhere, and closes again from where it already is.
func (a *App) toggleSettings() {
	if a.settingsOpen {
		a.closeSettings()
		return
	}
	a.openSettings(0)
}

// closeSettings puts the sheet away and hands the keyboard back where it
// was: a file's editor, if one was on screen. A sheet that ate the focus
// on its way in gives it back on its way out, the way a native one does.
func (a *App) closeSettings() {
	if !a.settingsOpen {
		return
	}
	a.settingsOpen = false
	if t := a.activeTab(); t != nil && t.Kind == TabFile && t.Ed != nil {
		a.focusCode = t.key()
	}
}

// settingsModal is the settings sheet: a scrim over the window, a card
// with the pages beside it. Clicking the scrim — or pressing Escape —
// leaves without touching anything, so a sheet opened by mistake costs
// nothing.
func (a *App) settingsModal(c *ui.Context) {
	overlay := ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center)
	overlay.Children(func() {
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
			Background(scrimColor()).OnClick(a.closeSettings)
		card := ui.Column(c).Width(760).Height(540).MaxHeightPercent(92).ZIndex(1).
			Radius(design.RadiusWindow).Background(design.Surface).
			Border(1, design.Line).Clip()
		card = design.Shadow(card, 4)
		// The card holds the keyboard while the sheet is up: the editor
		// under it keeps its own focus otherwise, and a sheet that lets
		// keystrokes through to the file behind it edits that file. A
		// control inside the card that took the focus — a nav button, a
		// radio — keeps it: the card only reaches for the keyboard while
		// nothing of its own has it.
		if !card.FocusWithin() {
			card.Focus(ui.FocusOptions{PreventScroll: true})
		}
		card.Children(func() {
			a.settingsHeader(c)
			kit.Hairline(c)
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				a.settingsNav(c)
				ui.Column(c).Grow(1).Children(func() {
					kit.Hairline(c)
					ui.Scroll(c).Grow(1).Children(func() {
						ui.Column(c).Gap(14).Padding(16, 18, 20, 18).
							Children(func() { a.settingsPage(c) })
					})
				})
			})
		})
	})
}

// scrimColor is the wash over the window: heavier in the dark, where a
// light scrim would glow.
func scrimColor() ui.Color {
	if design.DarkMode() {
		return ui.RGBA(0, 0, 0, .52)
	}
	return ui.RGBA(20, 24, 31, .28)
}

func (a *App) settingsHeader(c *ui.Context) {
	ui.Row(c).Height(50).Padding(0, 12, 0, 12).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, kit.Settings).FontSize(14).TextColor(design.Ink3)
		ui.Text(c, "设置").FontSize(14).FontWeight(600).TextColor(design.Ink).Grow(1)
		kit.IconButtonSized(c, kit.X, 26, 11, design.Ink3, "关闭", a.closeSettings)
	})
}

// settingsNav is the column of pages. It is a radio group: the page on
// screen is the one chosen, marked with the accent tint rather than a
// dot, the way the rail marks its own.
func (a *App) settingsNav(c *ui.Context) {
	ui.Column(c).Width(168).Shrink(0).Padding(10).Gap(2).Children(func() {
		for i, cat := range settingsCats {
			i, cat := i, cat
			b := ui.ButtonBase(c).Height(32).FillWidth().PaddingX(9).Gap(8).
				Radius(design.RadiusControl).Cursor(ui.CursorPointer).Justify(ui.Start)
			hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
			if i == a.settingsTab {
				b.Background(design.AccentTint)
			}
			b.Children(func() {
				ink := design.Ink2
				if i == a.settingsTab {
					ink = design.AccentInk
				}
				ui.Icon(c, cat.icon).FontSize(13).TextColor(ink)
				ui.Text(c, cat.label).FontSize(12.5).FontWeight(500).TextColor(ink)
			})
			b.Label(cat.label)
			b.OnClick(func() { a.selectSettingsTab(i) })
		}
	})
}

// settingsPage draws the page on screen.
func (a *App) settingsPage(c *ui.Context) {
	switch a.settingsTab {
	case 1:
		a.editorSettings(c)
	case 2:
		a.agentSettings(c)
	case 3:
		a.workspaceSettings(c)
	case 4:
		a.aboutSettings(c)
	case 5:
		a.hookSettings(c)
	case 6:
		a.extensionsPage(c)
	default:
		a.appearanceSettings(c)
	}
}

// settingsCard is one group of the sheet: a titled card with an optional
// trailing control, holding the page's body.
func settingsCard(c *ui.Context, icon *ui.SVG, title string, trailing func(), body func()) {
	card := ui.Column(c).Radius(design.RadiusCard).Background(design.Surface).
		Border(1, design.Line).Clip()
	card = design.Shadow(card, 1)
	card.Children(func() {
		ui.Row(c).Height(40).Padding(0, 13).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(design.Ink3)
			ui.Text(c, title).FontSize(12.8).FontWeight(600).TextColor(design.Ink).Grow(1)
			if trailing != nil {
				trailing()
			}
		})
		kit.Hairline(c)
		ui.Column(c).Padding(13).Gap(10).Children(func() { body() })
	})
}

// settingsRadio is one choice of a group: a row with a dot that fills
// when it is the chosen one.
func settingsRadio(c *ui.Context, label, hint string, on bool, pick func()) {
	b := ui.ButtonBase(c).Height(34).FillWidth().PaddingX(9).Gap(9).
		Radius(design.RadiusControl).Cursor(ui.CursorPointer).Justify(ui.Start)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		dot := ui.Box(c).Size(14, 14).Radius(999).Shrink(0)
		if on {
			dot.Border(4, design.Accent)
		} else {
			dot.Border(1, design.LineStrong)
		}
		ui.Text(c, label).FontSize(12.5).TextColor(design.Ink).Grow(1).SingleLine()
		if hint != "" {
			ui.Text(c, hint).FontSize(11.5).TextColor(design.Ink3).SingleLine()
		}
	})
	b.Label(label)
	b.OnClick(pick)
}

// settingsSwitch is a switch row: the track fills with the accent when it
// is on, and the knob slides over. It is drawn rather than taken from
// ui.Switch because the sheet needs to hear the change and write it to
// the state file, which a *bool toggle on its own cannot say.
func settingsSwitch(c *ui.Context, label, hint string, on bool, onChange func(bool)) {
	b := ui.ButtonBase(c).Height(34).FillWidth().PaddingX(9).Gap(9).
		Radius(design.RadiusControl).Cursor(ui.CursorPointer).Justify(ui.Start)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(design.Ink).Grow(1).SingleLine()
		if hint != "" {
			ui.Text(c, hint).FontSize(11.5).TextColor(design.Ink3).SingleLine()
		}
		// The track is a row: a Box would take Justify as its vertical axis
		// and drop the knob to the floor of the track.
		track := ui.Row(c).Width(34).Height(20).Radius(999).Shrink(0).AlignItems(ui.Center)
		if on {
			track.Background(design.Accent)
			track.Justify(ui.End).Padding(0, 3, 0, 0)
		} else {
			track.Background(design.LineStrong)
			track.Justify(ui.Start).Padding(0, 0, 0, 3)
		}
		track.Children(func() {
			ui.Box(c).Size(14, 14).Radius(999).Background(design.Surface)
		})
	})
	b.Label(label)
	b.OnClick(func() { onChange(!on) })
}

// appearanceSettings is the theme, as the preview tiles the page used to
// show, plus whether the sidebar opens with the window.
func (a *App) appearanceSettings(c *ui.Context) {
	settingsCard(c, kit.CircleHalf, "外观", nil, func() {
		ui.Row(c).Gap(10).Children(func() {
			for _, ap := range appearances {
				a.appearanceTile(c, ap)
			}
		})
	})
	settingsCard(c, kit.PanelLeft, "窗口", nil, func() {
		settingsSwitch(c, "启动时展开侧栏", "会话列表跟着窗口一起打开", !a.collapsed, func(on bool) {
			a.collapsed = !on
			a.saveState()
		})
	})
}

// editorSettings is how a file's text gets back to disk.
func (a *App) editorSettings(c *ui.Context) {
	settingsCard(c, kit.Save, "自动保存", nil, func() {
		ui.Text(c, "未保存的修改用一个圆点标记。自动保存只写已经打开的文件，不会新建或删除任何东西。").
			FontSize(11.8).TextColor(design.Ink2)
		kit.Segmented(c, []string{"关闭", "失焦时", "定时"},
			autoSaveIndex(a.autoSave), func(i int) {
				a.setAutoSave(autoSaveModes[i].value)
			})
		if a.autoSave == "delay" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "停止打字后").FontSize(12).TextColor(design.Ink2)
				kit.Segmented(c, delayLabels(), delayIndex(a.autoSaveDelay), func(i int) {
					a.setAutoSaveDelay(autoSaveDelays[i].ms)
				})
				ui.Text(c, "保存").FontSize(12).TextColor(design.Ink2)
			})
		}
		ui.Text(c, autoSaveHint(a.autoSave)).FontSize(11.5).TextColor(design.Ink3)
	})
	settingsCard(c, kit.FileCode, "源码视图", nil, func() {
		ui.Text(c, "代码不折行，长行靠横向滚动；Markdown 折行，方便阅读。").
			FontSize(11.8).TextColor(design.Ink2)
		ui.Text(c, "每个标签记着自己的折行方式，双击标签标题可以切换。").
			FontSize(11.5).TextColor(design.Ink3)
	})
}

func autoSaveIndex(v string) int {
	for i, m := range autoSaveModes {
		if m.value == normalizeAutoSave(v) {
			return i
		}
	}
	return 0
}

func delayLabels() []string {
	out := make([]string, len(autoSaveDelays))
	for i, d := range autoSaveDelays {
		out[i] = d.label
	}
	return out
}

func delayIndex(ms int) int {
	for i, d := range autoSaveDelays {
		if d.ms == normalizeAutoSaveDelay(ms) {
			return i
		}
	}
	return 1
}

func autoSaveHint(v string) string {
	for _, m := range autoSaveModes {
		if m.value == v {
			return m.hint + shortcutLabel("。⌘S 随时手动保存。")
		}
	}
	return ""
}

// agentSettings is what the composer's chips carry, in one place: the
// model, how hard it thinks, and what it may do without asking.
func (a *App) agentSettings(c *ui.Context) {
	settingsCard(c, kit.CPU, "模型", nil, func() {
		if len(a.models) == 0 {
			if a.agent == agentapi.KindDeepSeek {
				ui.Text(c, "首次发送使用 DSH 配置的默认模型，之后可选择该会话提供的模型。").FontSize(12).TextColor(design.Ink2)
				return
			}
			ui.Text(c, "正在读取 "+agentLabel(a.agent)+" 的模型列表…").
				FontSize(11.8).TextColor(design.Ink2)
			return
		}
		ui.Column(c).Gap(2).Children(func() {
			for _, mo := range a.models {
				label := mo.DisplayName
				if label == "" {
					label = mo.Model
				}
				model := mo.Model
				b := ui.ButtonBase(c).Height(34).FillWidth().PaddingX(9).Gap(9).
					Radius(design.RadiusControl).Cursor(ui.CursorPointer)
				hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
				b.Children(func() {
					ui.Text(c, label).FontSize(12.5).TextColor(design.Ink).SingleLine().Grow(1)
					if a.model == model {
						ui.Icon(c, kit.Check).FontSize(14).TextColor(design.Accent)
					}
				})
				b.Label(label).AccessSelected(a.model == model).OnClick(func() {
					a.model = model
					a.effort = a.selectedEffort()
					a.saveState()
				})
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).Children(func() {
			ui.Text(c, "推理强度").FontSize(12).TextColor(design.Ink2)
			a.effortSlider(c)
			ui.Text(c, a.effortLabel(a.selectedEffort())).FontSize(11.5).TextColor(design.Ink2)
		})
	})
	settingsCard(c, kit.Corner, "权限", nil, func() {
		if a.agent == agentapi.KindDeepSeek {
			ui.Text(c, "权限由 DeepSeek Harness 的 acp 配置管理。收到审批请求时，可单次允许或拒绝。").FontSize(12).TextColor(design.Ink2)
			return
		}
		// Claude Code's modes do not split into a policy and a sandbox,
		// so its card is one list of the modes the CLI actually has.
		if a.agent == agentapi.KindClaude {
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

// workspaceSettings is the folder this window works in.
func (a *App) workspaceSettings(c *ui.Context) {
	settingsCard(c, kit.Folder, "工作区", nil, func() {
		ui.Text(c, filepath.Base(a.workdir())).FontSize(13).FontWeight(600).
			TextColor(design.Ink)
		ui.Text(c, a.workdir()).Font(design.Mono).FontSize(10.5).
			TextColor(design.Ink3).SingleLine().Ellipsis("…")
		ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(func() {
			kit.QuietButton(c, "切换文件夹…", a.pickFolder)
		})
		ui.Text(c, "文件树、搜索、Git 和终端都只在这个文件夹里工作。").
			FontSize(11.5).TextColor(design.Ink3)
	})
}

// aboutSettings names the build and where to take it from here.
func (a *App) aboutSettings(c *ui.Context) {
	settingsCard(c, kit.Book, "关于", nil, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Yaha Code").FontSize(13).FontWeight(600).TextColor(design.Ink)
			kit.Tag(c, "v"+appVersion, design.Ink2, design.Inset)
		})
		ui.Text(c, "Yaha Code 使用 MyGo 原生界面，支持 Codex、Claude Code 和 DeepSeek Harness。").
			FontSize(11.8).TextColor(design.Ink2)
		if a.signedIn && a.account.Email != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
				ui.Icon(c, kit.CircleDot).FontSize(11).TextColor(design.Green)
				ui.Text(c, a.account.Email).FontSize(11.8).TextColor(design.Ink2)
				if a.account.PlanType != "" {
					kit.Tag(c, a.plan(), design.AccentInk, design.AccentTint)
				}
			})
		}
		ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(func() {
			kit.QuietButton(c, "使用文档", func() { openBrowser("https://mygo.run/zh/docs/ui") })
			kit.QuietButton(c, "项目主页", func() { openBrowser("https://github.com/jianjunx/my-codex") })
		})
	})
	settingsCard(c, kit.Monitor, "运行环境", nil, func() {
		ui.Row(c).Gap(6).Children(func() {
			kit.Meta(c, "系统")
			ui.Text(c, runtime.GOOS+"/"+runtime.GOARCH).FontSize(11.8).TextColor(design.Ink2).Grow(1)
		})
		ui.Row(c).Gap(6).Children(func() {
			kit.Meta(c, "引擎")
			engine := "codex app-server"
			if a.cli != nil {
				engine = agentLabel(a.agent)
				if path := a.cli.BinaryPath(); path != "" {
					engine += " · " + path
				}
			}
			ui.Text(c, engine).Font(design.Mono).FontSize(11.5).
				TextColor(design.Ink2).Grow(1)
		})
	})
}

// openBrowser hands a URL to the desktop. A failure is silent: the sheet
// is not the place to complain about the browser.
func openBrowser(url string) {
	_ = launchFile(url, false)
}
