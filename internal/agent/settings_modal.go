package agent

import (
	"path/filepath"
	"runtime"

	"my-codex/internal/agentapi"
	"my-codex/internal/brand"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appVersion is the release this binary was built from, the one mygo.json
// carries. It is read by hand rather than at build time: the app has no
// stamping step, and a number that drifts is worse than a plain one.
const appVersion = "0.1.0"

// Software pages have stable IDs. Agent pages follow engineKinds, even if
// an unavailable engine is omitted from the navigation.
const (
	settingsAppearance = iota
	settingsEditor
	settingsAbout
	settingsWorkspace
	settingsFirstAgent
)

var softwarePages = []struct {
	tab   int
	label string
	icon  *ui.SVG
}{
	{settingsAppearance, "外观", kit.CircleHalf},
	{settingsEditor, "编辑器", kit.FileCode},
	{settingsWorkspace, "工作区", kit.Folder},
	{settingsAbout, "关于", kit.Book},
}

func (a *App) settingsEngine(tab int) agentapi.Kind {
	i := tab - settingsFirstAgent
	if i < 0 || i >= len(engineKinds) || !a.agentReady(engineKinds[i]) {
		return agentapi.KindNone
	}
	return engineKinds[i]
}

func (a *App) selectSettingsTab(tab int) {
	if tab < 0 || tab >= settingsFirstAgent && a.settingsEngine(tab) == agentapi.KindNone {
		tab = settingsAppearance
	}
	a.settingsTab, a.settingsSection = tab, sectionModels
	if a.settingsEngine(tab) == dshKind {
		a.loadProviders()
	}
	a.settingsForm, a.settingsQuery = nil, ""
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
	a.openSettings(settingsAppearance)
}

// closeSettings puts the sheet away and hands the keyboard back where it
// was: a file's editor, if one was on screen. A sheet that ate the focus
// on its way in gives it back on its way out, the way a native one does.
func (a *App) closeSettings() {
	if !a.settingsOpen {
		return
	}
	a.settingsOpen = false
	a.settingsView = settingsViewState{}
	a.settingsForm, a.settingsQuery = nil, ""
	if t := a.activeTab(); t != nil && t.Kind == TabFile && t.Ed != nil {
		a.focusCode = t.key()
	}
}

// Retain the scroll position across background updates until navigation
// replaces the page or its form.
type settingsViewState struct {
	tab, section int
	form         *settingsForm
	scroll       *ui.ScrollState
}

const (
	settingsNavWidth     = 208
	settingsHeaderHeight = 52
)

func (a *App) settingsModal() {
	// Keep navigation local to this sheet even when another view of the
	// same model mounts. Page actions still belong to the original window.
	revision := a.revision
	var pages region
	pages.show(func() {
		a.revision = revision
		a.settingsSheet(&pages)
	})
}

func (a *App) settingsSheet(pages *region) {
	kind := a.settingsEngine(a.settingsTab)
	if a.settingsTab >= settingsFirstAgent && kind == agentapi.KindNone {
		a.selectSettingsTab(settingsAppearance)
	}
	overlay := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center))
	overlay.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Background(scrimColor())).OnClick(a.action(a.closeSettings))
		card := ui.Column().Style(s.Width(976), s.Height(660), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(92)), s.ZIndex(1), s.Radius(design.RadiusWindow), s.BorderWidth(1), s.BorderColor(design.LineStrong), s.Overflow(s.Clip))
		card = design.Shadow(card, 4)
		// Block clicks on unused space from reaching the backdrop. Take
		// focus only on entry so DynamicOn can restore a field and its caret.
		card.TabStop(false).OnClick(func() {})
		view := &a.settingsView
		if view.scroll == nil {
			card.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if view.scroll == nil || view.tab != a.settingsTab || view.section != a.settingsSection || view.form != a.settingsForm {
			*view = settingsViewState{tab: a.settingsTab, section: a.settingsSection, form: a.settingsForm, scroll: ui.NewScrollState()}
		}
		card.Children(func() {
			// The sheet sits over the painted workspace. Sample that layer
			// only under the navigation and the rounded corners beside it.
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
				s.Width(settingsNavWidth+design.RadiusWindow)).Material(glass.Glass{})
			ui.Row().Style(s.Grow(1), s.Align(s.Stretch), s.Background(design.Page.Alpha(sidebarOpacity))).Children(func() {
				ui.Column().Style(s.Width(settingsNavWidth), s.NoShrink(true)).Children(func() { a.settingsNav(pages) })
				ui.Column().Key(a.settingsTab).Style(s.Width(0), s.Grow(1), s.Background(design.Surface),
					s.Radius(design.RadiusWindow, 0, 0, design.RadiusWindow), s.BorderColor(design.Line),
					s.BorderWidth(0, 0, 0, 1), s.Overflow(s.Clip)).Children(func() {
					a.settingsHeader(kind)
					if kind != agentapi.KindNone {
						a.agentSettingsTabs(kind, pages)
					}
					kit.Hairline()
					ui.ScrollView().TrackScroll(view.scroll).Key(struct {
						Section int
						Form    *settingsForm
					}{a.settingsSection, a.settingsForm}).Style(s.Grow(1)).ScrollbarStyle(design.PaneScrollbar).Children(func() {
						ui.Column().Style(s.Gap(16), s.Padding(20, 24, 24, 24)).
							Children(func() { a.settingsPage() })
					})
				})
			})
		})
	})
}

func scrimColor() s.Color {
	if design.DarkMode() {
		return s.RGBA(0, 0, 0, .44)
	}
	return s.RGBA(0, 0, 0, .30)
}

func (a *App) settingsHeader(kind agentapi.Kind) {
	ui.Row().Style(s.Height(settingsHeaderHeight), s.NoShrink(true), s.Padding(0, 16, 0, 24), s.Gap(8), s.Align(s.Center)).Children(func() {
		if kind != agentapi.KindNone {
			ui.Icon(engineIcon(kind)).Style(s.FontSize(18), s.TextColor(design.Ink))
			ui.Text(agentLabel(kind)).Style(s.FontSize(design.SizeLG), s.FontWeight(600), s.TextColor(design.Ink))
			ui.Spacer().Style(s.Grow(1))
			ui.Icon(kit.Folder).Style(s.FontSize(14), s.TextColor(design.Ink2))
			ui.Text(filepath.Base(a.workdir())).Style(s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(200), s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.Margin(0, 8, 0, 0)).Tooltip(a.workdir())
		} else {
			for _, page := range softwarePages {
				if page.tab == a.settingsTab {
					ui.Text(page.label).Style(s.FontSize(design.SizeLG), s.FontWeight(600), s.TextColor(design.Ink), s.Grow(1))
					break
				}
			}
		}
		kit.IconButtonSized(kit.X, tabButton, panelActionIconSize, design.Ink2, "关闭设置", a.action(a.closeSettings)).Label("关闭设置")
	})
}

func (a *App) settingsNav(pages *region) {
	ui.Row().Style(s.Height(settingsHeaderHeight), s.NoShrink(true), s.Padding(0, 22), s.Gap(9), s.Align(s.Center)).Children(func() {
		ui.Icon(kit.Settings).Style(s.FontSize(18), s.TextColor(design.Ink))
		ui.Text("设置").Style(s.FontSize(design.SizeLG), s.FontWeight(600), s.TextColor(design.Ink))
	})
	group := func(title string) {
		ui.Text(title).Style(s.FontSize(design.SizeSM), s.FontWeight(500), s.TextColor(design.Ink2), s.Padding(6, 10))
	}
	entry := func(tab int, label string, icon *ui.SVG) {
		selected := a.settingsTab == tab
		b := ui.ButtonBase().Key(tab).Style(s.Height(36), s.Width(s.Fill), s.Padding(0, 10, 0, 10), s.Gap(10), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer), s.Justify(s.Start)).
			Label(label).AccessSelected(selected)
		ink, weight := design.Ink2, 500
		if selected {
			ink, weight = design.AccentInk, 600
			b.Style(s.Background(design.AccentTint))
		} else {
			hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
		}
		b.Children(func() {
			glyph := ui.Icon(icon).Style(s.FontSize(16), s.TextColor(ink), s.NoShrink(true))
			if icon == kit.DeepSeek {
				glyph.Style(s.FontSize(19), s.Margin(0, -1.5))
			}
			ui.Text(label).Style(s.FontSize(design.SizeMD), s.FontWeight(s.Weight(weight)), s.TextColor(ink), s.SingleLine(true))
		})
		b.OnClick(func() {
			if !selected {
				a.selectSettingsTab(tab)
				pages.refresh()
			}
		})
	}
	ui.ScrollView().Style(s.Grow(1)).ScrollbarStyle(design.PaneScrollbar).Children(func() {
		ui.Column().Style(s.Padding(4, 12, 12, 12), s.Gap(2)).Children(func() {
			group("软件设置")
			for _, page := range softwarePages {
				entry(page.tab, page.label, page.icon)
			}
			ui.Box().Style(s.Height(1), s.Background(design.LineStrong), s.Margin(10, 10, 6, 10))
			group("Agent 设置")
			found := false
			for i, kind := range engineKinds {
				if a.agentReady(kind) {
					entry(settingsFirstAgent+i, agentLabel(kind), engineIcon(kind))
					found = true
				}
			}
			if !found {
				hint := "暂无可用 Agent，可在新任务页安装。"
				if a.conn == ConnConnecting {
					hint = "正在检测 Agent…"
				}
				ui.Text(hint).Style(s.Padding(6, 10), s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
			}
		})
	})
}

func (a *App) settingsPage() {
	switch a.settingsTab {
	case settingsEditor:
		a.editorSettings()
	case settingsWorkspace:
		a.workspaceSettings()
	case settingsAbout:
		a.aboutSettings()
	default:
		if kind := a.settingsEngine(a.settingsTab); kind != agentapi.KindNone {
			a.agentSettings(kind)
		} else {
			a.appearanceSettings()
		}
	}
}

// settingsCard is one group of the sheet: a titled card with an optional
// trailing control, holding the page's body.
func settingsCard(icon *ui.SVG, title string, trailing func(), body func()) {
	card := ui.Column().Style(s.Radius(design.RadiusCard), s.Background(design.Surface), s.BorderWidth(1), s.BorderColor(design.LineStrong), s.Overflow(s.Clip))
	card.Children(func() {
		ui.Row().Style(s.Height(44), s.Padding(0, 16, 0, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(design.Ink2))
			ui.Text(title).Style(s.FontSize(design.SizeBase), s.FontWeight(600), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
			if trailing != nil {
				trailing()
			}
		})
		kit.Hairline()
		ui.Column().Style(s.Padding(16), s.Gap(12)).Children(func() { body() })
	})
}

// settingsRadio is one choice of a group: a row with a dot that fills
// when it is the chosen one.
func (a *App) settingsRadio(label, hint string, on bool, pick func()) {
	b := ui.ButtonBase().Style(s.Height(34), s.Width(s.Fill), s.Padding(0, 9, 0, 9), s.Gap(9), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer), s.Justify(s.Start))
	hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		dot := ui.Box().Style(s.Width(14), s.Height(14), s.Radius(999), s.NoShrink(true))
		if on {
			dot.Style(s.BorderWidth(4), s.BorderColor(design.Accent))
		} else {
			dot.Style(s.BorderWidth(1), s.BorderColor(design.Focus))
		}
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true))
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.SingleLine(true))
		}
	})
	b.Label(label).AccessSelected(on)
	b.OnClick(a.action(pick))
}

// settingsSwitch aligns its label, hint and toggle with the radio rows.
func (a *App) settingsSwitch(label, hint string, on bool, onChange func(bool)) {
	b := ui.ButtonBase().Style(s.Height(34), s.Width(s.Fill), s.Padding(0, 9, 0, 9), s.Gap(9), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer), s.Justify(s.Start))
	hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true))
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.SingleLine(true))
		}
		// The track is a row: a Box would take Justify as its vertical axis
		// and drop the knob to the floor of the track.
		track := ui.Row().Style(s.Width(34), s.Height(20), s.Radius(999), s.NoShrink(true), s.Align(s.Center))
		if on {
			track.Style(s.Background(design.Accent))

			track.Style(s.Justify(s.End), s.Padding(0, 3, 0, 0))
		} else {
			track.Style(s.Background(design.Focus))

			track.Style(s.Justify(s.Start), s.Padding(0, 0, 0, 3))
		}
		track.Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14), s.Radius(999), s.Background(design.Surface))
		})
	})
	b.Label(label)
	b.OnClick(a.action(func() { onChange(!on) }))
}

// appearanceSettings previews each theme and controls the startup sidebar.
func (a *App) appearanceSettings() {
	settingsCard(kit.CircleHalf, "主题模式", nil, func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			for _, ap := range appearances {
				a.appearanceTile(ap)
			}
		})
	})
	settingsCard(kit.PanelLeft, "窗口", nil, func() {
		a.settingsSwitch("启动时展开侧栏", "会话列表跟着窗口一起打开", !a.collapsed, func(on bool) {
			a.collapsed = !on
			a.saveState()
		})
	})
}

// editorSettings is how a file's text gets back to disk.
func (a *App) editorSettings() {
	settingsCard(kit.Save, "自动保存", nil, func() {
		ui.Text("未保存的修改用一个圆点标记。自动保存只写已经打开的文件，不会新建或删除任何东西。").
			Style(s.FontSize(11.8), s.TextColor(design.Ink2))
		ui.Row().Children(func() {
			kit.Segmented([]string{"关闭", "失焦时", "定时"},
				autoSaveIndex(a.autoSave), func(i int) {
					defer a.refresh()
					a.setAutoSave(autoSaveModes[i].value)
				})
		})

		if a.autoSave == "delay" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("停止打字后").Style(s.FontSize(12), s.TextColor(design.Ink2))
				kit.Segmented(delayLabels(), delayIndex(a.autoSaveDelay), func(i int) {
					defer a.refresh()
					a.setAutoSaveDelay(autoSaveDelays[i].ms)
				})
				ui.Text("保存").Style(s.FontSize(12), s.TextColor(design.Ink2))
			})
		}
		ui.Text(autoSaveHint(a.autoSave)).Style(s.FontSize(11.5), s.TextColor(design.Ink3))
	})
	settingsCard(kit.FileCode, "源码视图", nil, func() {
		ui.Text("代码不折行，长行靠横向滚动；Markdown 折行，方便阅读。").
			Style(s.FontSize(11.8), s.TextColor(design.Ink2))
		ui.Text("每个标签记着自己的折行方式，双击标签标题可以切换。").
			Style(s.FontSize(11.5), s.TextColor(design.Ink3))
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

// workspaceSettings is the folder this window works in.
func (a *App) workspaceSettings() {
	settingsCard(kit.Folder, "当前文件夹", func() {
		kit.QuietButton("切换文件夹…", a.action(a.pickFolder))
	}, func() {
		ui.Text(filepath.Base(a.workdir())).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(design.Ink))
		ui.Text(a.workdir()).Style(s.Font(design.Mono), s.FontSize(10.5), s.TextColor(design.Ink3), s.SingleLine(true), s.Ellipsis("…"))
		ui.Text("文件树、搜索、Git 和终端都只在这个文件夹里工作。").
			Style(s.FontSize(11.5), s.TextColor(design.Ink3))
	})
}

// aboutSettings names the build and where to take it from here.
func (a *App) aboutSettings() {
	settingsCard(kit.Book, "应用信息", nil, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			brand.Icon(32)
			ui.Text("Yaha Code").Style(s.FontSize(design.SizeLG), s.FontWeight(600), s.TextColor(design.Ink))
			kit.Tag("v"+appVersion, design.Ink2, design.Inset)
		})
		ui.Text("Yaha Code 使用 MyGo 原生界面，支持 Codex、Claude Code 和 DeepSeek Harness。").
			Style(s.FontSize(11.8), s.TextColor(design.Ink2))
		ui.Row().Style(s.Gap(8), s.Margin(4, 0, 0, 0)).Children(func() {
			kit.QuietButton("使用文档", a.action(func() { openBrowser("https://mygo.run/zh/docs/ui") }))
			kit.QuietButton("项目主页", a.action(func() { openBrowser("https://github.com/jianjunx/my-codex") }))
		})
	})
	settingsCard(kit.Monitor, "运行环境", nil, func() {
		ui.Row().Style(s.Gap(6)).Children(func() {
			kit.Meta("系统")
			ui.Text(runtime.GOOS+"/"+runtime.GOARCH).Style(s.FontSize(11.8), s.TextColor(design.Ink2), s.Grow(1))
		})
	})
}

// openBrowser hands a URL to the desktop. A failure is silent: the sheet
// is not the place to complain about the browser.
func openBrowser(url string) {
	_ = launchFile(url, false)
}
