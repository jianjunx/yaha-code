package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// home is the empty state: a brand eyebrow, the greeting, the Prompt Bar
// composer, a row of Recommendation Cards, and the keyboard hints. The
// striped page ground of the window shows around them.
func (a *App) home(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 0, 30, 0).Children(func() {
			if a.conn == ConnFailed {
				a.errorBanner(c)
			}
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, kit.Sparkle).FontSize(12).TextColor(design.Accent)
				ui.Text(c, "MY CODEX").Font(design.Mono).FontSize(9.8).FontWeight(600).
					TextColor(design.Ink3).LetterSpacing(.18)
			})
			ui.Box(c).Height(13)
			ui.Text(c, "Let's cook, "+a.greetingName()).FontSize(35).FontWeight(600).
				TextColor(design.Ink).TextAlign(ui.Center).LetterSpacing(-1.1)
			ui.Text(c, "一个项目，一个任务，剩下的交给 Codex。").
				FontSize(12.8).TextColor(design.Muted).TextAlign(ui.Center).Margin(9, 0, 0, 0)
			ui.Box(c).Height(28)
			ui.Column(c).Width(a.homeWidth(c)).Children(func() {
				a.composer(c)
			})
			ui.Box(c).Height(16)
			a.suggestions(c)
			ui.Box(c).Height(20)
			a.homeHints(c)
		})
	})
}

// homeHints is the quiet shortcut legend under the cards: the three ways
// into a prompt that are not typing a sentence.
func (a *App) homeHints(c *ui.Context) {
	hint := func(key, label string) {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			kit.Key(c, key)
			ui.Text(c, label).FontSize(10.5).TextColor(design.Ink3)
		})
	}
	ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
		hint("⌘K", "搜索任务")
		hint("@", "引用文件")
		hint("/", "命令")
	})
}

// suggestions is Beautiful UI's Recommendation Card: a compact white card
// with a title, a muted reason, and a tinted confidence tag.
func (a *App) suggestions(c *ui.Context) {
	ideas := []struct{ title, detail, tag, tagKind, prompt string }{
		{"读懂这个仓库", "画出目录结构，说明入口与关键模块", "Explore", "blue", "帮我梳理这个仓库的结构和入口，标出关键模块"},
		{"跑一遍测试", "执行测试套件，把失败项归纳成清单", "Verify", "green", "跑一遍测试，把失败的原因整理成清单"},
		{"准备提交", "查看改动、写提交信息并给出建议", "Commit", "orange", "看一下当前改动，帮我写一条提交信息"},
	}
	ui.Row(c).Gap(10).Width(a.homeWidth(c)).Children(func() {
		for _, idea := range ideas {
			idea := idea
			card := ui.ButtonBase(c).Height(86).Padding(12, 13).Column().
				AlignItems(ui.Start).Radius(design.RadiusCard).Background(design.Surface).
				Grow(1).Cursor(ui.CursorPointer)
			card = design.Shadow(card, 1)
			hoverSurface(card, design.Surface, design.SurfaceHi, design.Inset)
			card.Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).FillWidth().Children(func() {
					ui.Text(c, idea.title).FontSize(12.5).FontWeight(600).
						TextColor(design.Ink).SingleLine().Grow(1)
					if card.Hovered() {
						ui.Icon(c, kit.ArrowUpRight).FontSize(12).TextColor(design.Accent)
					}
				})
				ui.Text(c, idea.detail).FontSize(11.4).TextColor(design.Ink2).
					LineHeight(1.45).MaxLines(2).Grow(1)
				kit.StatusTag(c, idea.tag, idea.tagKind)
			})
			card.Label(idea.title)
			card.OnClick(func() {
				a.update(func() {
					a.draft = idea.prompt
					a.focusComposer = true
				})
			})
		}
	})
}

// homeWidth is the composer's width: the reference's 720 DIPs, or what fits.
func (a *App) homeWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	w -= a.sideW + a.sideWidth() + 96
	if w > 724 {
		return 724
	}
	if w < 400 {
		return 400
	}
	return w
}

// errorBanner explains a failed connection and offers a retry.
func (a *App) errorBanner(c *ui.Context) {
	card := ui.Column(c).Padding(12, 14).Radius(design.RadiusCard).Background(design.RedTint).
		Border(1, design.RedLine).Width(a.homeWidth(c)).Margin(0, 0, 18, 0).Gap(5)
	card = design.Shadow(card, 2)
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, kit.Alert).FontSize(13).TextColor(design.Red)
			ui.Text(c, "没能启动 Codex app-server").FontSize(12.5).FontWeight(600).TextColor(design.Text).Grow(1)
			kit.SecondaryButton(c, "重试", func() {
				a.errText = ""
				a.conn = ConnConnecting
				a.connect()
			})
		})
		ui.Text(c, a.errText).FontSize(11.5).TextColor(design.Muted).MaxLines(3).Selectable()
	})
}

// composer is Beautiful UI's Prompt Bar: a white window-rounded card with a
// hairline and a layered lift, a source strip, the text area, and a row of
// compact controls ending in the blue send action.
func (a *App) composer(c *ui.Context) {
	outer := ui.Column(c).Radius(design.RadiusWindow).Background(design.Surface).Clip()
	outer = design.Shadow(outer, 2)
	outer.Children(func() {
		a.contextStrip(c)

		if len(a.attachments) > 0 {
			ui.Row(c).Gap(6).Padding(8, 12, 0, 12).Wrap().Children(func() {
				for i, att := range a.attachments {
					index := i
					chip := ui.Row(c).Height(23).PaddingX(8).Gap(6).Radius(design.RadiusChip).
						Background(design.Inset).AlignItems(ui.Center)
					chip.Children(func() {
						ic := kit.FileText
						if att.Image {
							ic = kit.Layers
						}
						ui.Icon(c, ic).FontSize(12).TextColor(design.Ink3)
						ui.Text(c, att.Name).FontSize(11.5).TextColor(design.Text).SingleLine()
						kit.IconButtonSized(c, kit.X, 16, 9, design.Ink3, "移除", func() {
							a.removeAttachment(index)
						})
					})
					chip.Tooltip(att.Path)
				}
			})
		}

		ui.Box(c).Padding(11, 14, 3, 14).Children(func() {
			ta := ui.TextAreaBase(c, &a.draft).Placeholder("描述你要做的事，@ 引用文件").
				Lines(1, 8).FontSize(13.5).TextColor(design.Text).
				PlaceholderColor(design.Faint).WidthPercent(100).MinHeight(26)
			ta.Label("描述你要做的事")
			if a.focusComposer {
				a.focusComposer = false
				ta.Focus()
			}
			ta.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					text := strings.TrimSpace(k.Text())
					k.SetText("")
					a.submit(text)
					return true
				}
				return false
			})
		})

		kit.SoftRule(c)

		ui.Row(c).Padding(5, 8, 8, 8).Gap(1).AlignItems(ui.Center).Children(func() {
			a.attachButton(c)
			a.approvalChip(c)
			a.sandboxChip(c)
			ui.Spacer(c).Grow(1)
			a.modelChip(c)
			a.effortChip(c)
			kit.IconButtonSized(c, kit.Mic, 26, 13.5, design.Ink3, "语音输入（即将支持）", func() {
				a.setNotice("语音输入即将到来")
			})
			ui.Box(c).Width(4)
			a.sendButton(c)
		})
	})
}

// contextStrip is the row of Context Cards / source chips above the input.
func (a *App) contextStrip(c *ui.Context) {
	ui.Row(c).Height(38).Padding(4, 9, 0, 9).Gap(3).AlignItems(ui.Center).Children(func() {
		kit.Chip(c, kit.Monitor, "This Computer", func() {
			a.setNotice("本机环境：命令直接在这台 Mac 上运行")
		}).TextColor(design.Muted)

		folder := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).
			Background(design.Inset).Cursor(ui.CursorPointer)
		hoverSurface(folder, design.Inset, design.Hover2, design.Hover2)
		folder.Children(func() {
			ui.Icon(c, kit.Folder).FontSize(11.5).TextColor(design.Ink3)
			ui.Text(c, a.projectName()).FontSize(11.5).FontWeight(500).TextColor(design.Ink).SingleLine()
			ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Ink3)
		})
		folder.Label("切换项目")
		folder.Tooltip("项目文件夹 " + a.workdir())
		a.workspaceMenu(folder)

		ui.Spacer(c).Grow(1)
		if a.current != nil && a.current.Usage.Total() > 0 {
			ui.Text(c, "context "+a.current.Usage.String()).
				Font(design.Mono).FontSize(10).TextColor(design.Faint).PaddingX(6)
		}
	})
}

// attachButton adds pictures and files to the next message, from the file
// dialog or the clipboard.
func (a *App) attachButton(c *ui.Context) {
	b := kit.IconButtonSized(c, kit.Plus, 26, 14, design.Muted, "添加文件或图片", nil)
	b.PopoverMenu(func(m *ui.Menu) {
		if m.Item("选择文件或图片…").Chosen() {
			a.pickFiles()
		}
		if m.Item("粘贴剪贴板里的图片").Chosen() {
			a.pasteImage()
		}
	})
}

// pickFiles opens the system's file dialog.
func (a *App) pickFiles() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    "添加到这条消息",
		Multiple: true,
		Filters: []mygo.FileFilter{
			{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "heic"}},
			{Name: "所有文件", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		a.setNotice("打开文件对话框失败：" + err.Error())
		return
	}
	for _, path := range paths {
		a.addAttachment(path)
	}
}

// pasteImage writes the clipboard's picture to a temporary file, which is
// what the server takes as an input.
func (a *App) pasteImage() {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		a.setNotice("剪贴板里没有图片")
		return
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("my-codex-paste-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		a.setNotice("写入临时文件失败：" + err.Error())
		return
	}
	a.addAttachment(path)
}

func (a *App) addAttachment(path string) {
	if path == "" {
		return
	}
	image := isImagePath(path)
	a.attachments = append(a.attachments, Attachment{
		Path:  path,
		Name:  filepath.Base(path),
		Image: image,
	})
}

func (a *App) removeAttachment(i int) {
	if i >= 0 && i < len(a.attachments) {
		a.attachments = append(a.attachments[:i], a.attachments[i+1:]...)
	}
}

func (a *App) clearAttachments() {
	a.attachments = nil
}

func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".bmp":
		return true
	}
	return false
}

// attachmentImages and attachmentNotes split the pending attachments into
// the ones the server takes as pictures and the ones it learns from text.
func (a *App) attachmentImages() []string {
	var out []string
	for _, att := range a.attachments {
		if att.Image {
			out = append(out, att.Path)
		}
	}
	return out
}

func (a *App) attachmentNotes() string {
	var b strings.Builder
	for _, att := range a.attachments {
		if att.Image {
			continue
		}
		b.WriteString("\n\n@" + att.Path)
	}
	return b.String()
}

// approvalChip chooses when Codex may act without asking.
func (a *App) approvalChip(c *ui.Context) {
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(c, kit.Corner).FontSize(12).TextColor(design.Ink3)
		ui.Text(c, approvalLabel(a.approvalPolicy)).FontSize(11.5).TextColor(design.Ink2).SingleLine()
	})
	b.Label("审批策略")
	b.Tooltip(approvalHint(a.approvalPolicy))
	b.PopoverMenu(func(m *ui.Menu) {
		for _, mode := range approvalModes {
			item := m.Item(mode.label).Radio(a.approvalPolicy == mode.value)
			if mode.hint != "" {
				item.Subtitle(mode.hint)
			}
			if item.Chosen() {
				a.approvalPolicy = mode.value
				a.saveState()
			}
		}
	})
}

// sandboxChip chooses what the agent may touch on this machine.
func (a *App) sandboxChip(c *ui.Context) {
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(c, kit.Pin).FontSize(12).TextColor(design.Ink3)
		ui.Text(c, sandboxLabel(a.sandbox)).FontSize(11.5).TextColor(design.Ink2).SingleLine()
	})
	b.Label("沙盒")
	b.Tooltip(sandboxHint(a.sandbox))
	b.PopoverMenu(func(m *ui.Menu) {
		for _, mode := range sandboxModes {
			item := m.Item(mode.label).Radio(a.sandbox == mode.value)
			if mode.hint != "" {
				item.Subtitle(mode.hint)
			}
			if item.Chosen() {
				a.sandbox = mode.value
				a.saveState()
			}
		}
	})
}

var approvalModes = []struct{ value, label, hint string }{
	{"on-request", "交互式", "需要时先问你"},
	{"untrusted", "步步确认", "每条命令都先问你"},
	{"on-failure", "出错时才问", "沙盒里失败后再问你"},
	{"never", "自动执行", "从不询问，只在沙盒里跑"},
}

func approvalLabel(v string) string {
	for _, m := range approvalModes {
		if m.value == v {
			return m.label
		}
	}
	return "交互式"
}

func approvalHint(v string) string {
	for _, m := range approvalModes {
		if m.value == v {
			return "审批：" + m.hint
		}
	}
	return ""
}

var sandboxModes = []struct{ value, label, hint string }{
	{"workspace-write", "工作区可写", "读整台机器，只写当前仓库"},
	{"read-only", "只读", "只能读，改动一律先问你"},
	{"danger-full-access", "完全访问", "不加沙盒，可写整台机器"},
}

func sandboxLabel(v string) string {
	for _, m := range sandboxModes {
		if m.value == v {
			return m.label
		}
	}
	return "工作区可写"
}

func sandboxHint(v string) string {
	for _, m := range sandboxModes {
		if m.value == v {
			return "沙盒：" + m.hint
		}
	}
	return ""
}

func (a *App) modelChip(c *ui.Context) {
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(c, kit.CPU).FontSize(11).TextColor(design.Ink3)
		ui.Text(c, modelLabel(a.model)).FontSize(11.5).TextColor(design.Ink2).SingleLine()
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	b.Label("选择模型")
	b.PopoverMenu(func(m *ui.Menu) {
		for _, mo := range a.models {
			label := mo.DisplayName
			if label == "" {
				label = mo.Model
			}
			item := m.Item(label).Radio(a.model == mo.Model)
			if mo.Description != "" {
				item.Subtitle(mo.Description)
			}
			if item.Chosen() {
				a.model = mo.Model
				a.saveState()
			}
		}
		if len(a.models) > 0 {
			m.Separator()
		}
		m.Submenu("推理强度", func(sm *ui.Menu) {
			for _, e := range effortOptions {
				if sm.Item(e.label).Radio(a.effort == e.value).Chosen() {
					a.effort = e.value
				}
			}
		})
	})
}

func (a *App) effortChip(c *ui.Context) {
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, effortLabel(a.effort)).FontSize(11.5).TextColor(design.Ink2)
		ui.Text(c, "·").FontSize(10).TextColor(design.Faint)
		ui.Text(c, contextLabel(a)).Font(design.Mono).FontSize(10.5).TextColor(design.Faint)
	})
	b.Label("推理强度")
	b.PopoverMenu(func(m *ui.Menu) {
		for _, e := range effortOptions {
			if m.Item(e.label).Radio(a.effort == e.value).Chosen() {
				a.effort = e.value
				a.saveState()
			}
		}
	})
}

func (a *App) sendButton(c *ui.Context) {
	active := a.current != nil && a.current.Active
	enabled := strings.TrimSpace(a.draft) != "" && a.cli != nil
	if active {
		kit.SendButton(c, false, true, a.interrupt)
		return
	}
	kit.SendButton(c, enabled, false, func() { a.submit(strings.TrimSpace(a.draft)) })
}

// submit sends text, keeping the composer in sync with keyboard submits.
func (a *App) submit(text string) {
	if text == "" {
		return
	}
	a.draft = text
	a.send()
}

func modelLabel(id string) string {
	switch id {
	case "gpt-6.1-terra":
		return "GPT-6.1 Terra"
	case "gpt-6.1-sol":
		return "GPT-6.1 Sol"
	case "gpt-6-astra":
		return "GPT-6 Astra"
	}
	return shortModel(id)
}

var effortOptions = []struct{ value, label string }{
	{"minimal", "最低"},
	{"low", "低"},
	{"medium", "中"},
	{"high", "高"},
	{"xhigh", "最高"},
}

func effortLabel(v string) string {
	for _, e := range effortOptions {
		if e.value == v {
			return e.label
		}
	}
	return "中"
}

func contextLabel(a *App) string {
	if a.current != nil {
		if w := a.current.Usage.ContextWindow; w > 0 {
			return fmtTokens(w)
		}
		if n := a.current.Usage.Total(); n > 0 {
			return fmtTokens(n)
		}
	}
	return "500K"
}

func fmtTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1_000_000)) + "M"
	case n >= 1000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1000)) + "K"
	default:
		return "0"
	}
}

func trimZero(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "0"), ".")
}
