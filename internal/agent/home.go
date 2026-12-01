package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// home is the empty state: a greeting, the composer, and the keyboard hints.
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

// homeWidth is the composer's width: the reference's 720 DIPs, or what fits.
func (a *App) homeWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	w -= a.sideW + a.sideWidth(c) + 96
	if w > 724 {
		return 724
	}
	return maxf(w, 0)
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

// composer gives its floating outline an opaque fill so it masks only its own bounds.
func (a *App) composer(c *ui.Context) {
	outer := ui.Column(c).Radius(design.RadiusWindow, design.RadiusWindow, design.RadiusCard, design.RadiusCard).
		Border(1, design.Line).Background(design.Surface).Clip()
	outer.Children(func() {
		a.hookReviewCard(c)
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
			ta := ui.TextAreaBase(c, &a.draft).Placeholder("描述你要做的事，/ 指令，@ 引用文件").
				Lines(3, 8).FontSize(13.5).TextColor(design.Text).
				PlaceholderColor(design.Faint).WidthPercent(100).MinHeight(26)
			ta.Label("描述你要做的事")
			ta.OnChange(func() {
				a.pickerIndex = 0
				a.pickerOpen = len(a.composerOptions(a.draft)) > 0
				a.searchMention()
			})
			services := c.Services()
			ta.OnPaste(func(text string) bool {
				return text == "" && a.pasteImage(services)
			})
			if a.focusComposer {
				a.focusComposer = false
				ta.Focus()
			}
			ta.OnTextKey(func(k ui.TextKey) bool {
				if a.composerPickerKey(k) {
					return true
				}
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					text := strings.TrimSpace(k.Text())
					a.submit(text)
					k.SetText(a.draft)
					return true
				}
				return false
			})
			a.composerPicker(c, ta)
		})

		kit.SoftRule(c)

		ui.Row(c).Padding(5, 8, 8, 8).Gap(1).AlignItems(ui.Center).Children(func() {
			a.attachButton(c)
			a.permissionChip(c)
			ui.Spacer(c).Grow(1)
			a.modelChip(c)
			ui.Box(c).Width(4)
			a.sendButton(c)
		})
	})
}

// attachButton adds pictures and files to the next message, from the file
// dialog or the clipboard.
func (a *App) attachButton(c *ui.Context) {
	b := kit.IconButtonSized(c, kit.Plus, 26, 14, design.Muted, "添加文件或图片", nil)
	services := c.Services()
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("选择文件或图片…").Chosen() {
			a.pickFiles()
		}
		if m.Item("粘贴剪贴板里的图片").Chosen() {
			if !a.pasteImage(services) {
				a.setNotice("剪贴板里没有图片")
			}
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
func (a *App) pasteImage(services ui.Services) bool {
	var data []byte
	for _, item := range services.ReadClipboardData(transfer.PNG).Items() {
		data, _ = item.Read(transfer.PNG)
		if len(data) != 0 {
			break
		}
	}
	if len(data) == 0 {
		data = mygo.Clipboard.ReadImage()
	}
	if len(data) == 0 {
		return false
	}
	f, err := os.CreateTemp("", "yaha-code-paste-*.png")
	if err != nil {
		a.setNotice("创建临时文件失败：" + err.Error())
		return true
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(f.Name())
		a.setNotice("写入临时文件失败：" + err.Error())
		return true
	}
	a.attachments = append(a.attachments, Attachment{Path: f.Name(), Name: "粘贴的图片", Image: true})
	return true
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

func (a *App) permissionChip(c *ui.Context) {
	label := "自定义权限"
	switch {
	case a.sandbox == "danger-full-access" && a.approvalPolicy == "never":
		label = "完全访问"
	case a.sandbox == "workspace-write" && a.approvalPolicy == "on-request":
		label = "请求批准"
		if a.approvalReviewer == "auto_review" || a.approvalReviewer == "guardian_subagent" {
			label = "帮我批准"
		}
	}
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).
		Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(design.Ink2).SingleLine()
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	b.Label("权限模式").PopoverMenuButton(func(m *ui.Menu) {
		for _, mode := range []struct{ label, approval, reviewer, sandbox string }{
			{"请求批准", "on-request", "user", "workspace-write"},
			{"帮我批准", "on-request", "auto_review", "workspace-write"},
			{"完全访问", "never", "user", "danger-full-access"},
		} {
			if m.Item(mode.label).Checked(label == mode.label).Chosen() {
				a.approvalPolicy, a.approvalReviewer, a.sandbox = mode.approval, mode.reviewer, mode.sandbox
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

var sandboxModes = []struct{ value, label, hint string }{
	{"workspace-write", "工作区可写", "读整台机器，只写当前仓库"},
	{"read-only", "只读", "只能读，改动一律先问你"},
	{"danger-full-access", "完全访问", "不加沙盒，可写整台机器"},
}

func (a *App) modelChip(c *ui.Context) {
	b := ui.ButtonBase(c).Height(24).PaddingX(7).Gap(5).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Text(c, modelLabel(a.model)+" "+effortLabel(a.effort)).FontSize(11.5).TextColor(design.Ink2).SingleLine()
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	b.Label("选择模型")
	rowIndex := 0
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, mo := range a.models {
			label := mo.DisplayName
			if label == "" {
				label = mo.Model
			}
			item := m.Item(label)
			if a.model == mo.Model {
				item.Content(func(content ui.MenuItemContent) {
					ui.Row(content.Context).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(content.Context, label).TextColor(content.Text).SingleLine()
						ui.Text(content.Context, effortLabel(a.effort)).TextColor(content.Muted).SingleLine()
						ui.Spacer(content.Context).Grow(1)
						ui.Icon(content.Context, kit.Check).FontSize(13).TextColor(content.Text).Shrink(0)
					})
				})
			}
			if item.Chosen() {
				a.model = mo.Model
				a.saveState()
			}
		}
		if len(a.models) > 0 {
			m.Separator()
		}
		m.Item("推理强度").Content(func(content ui.MenuItemContent) {
			a.effortSlider(content.Context)
		})
	}, ui.PopoverMenuButtonOptions{Item: func(row ui.Element) {
		// The slider follows the model rows. Separators do not call Item.
		if rowIndex == len(a.models) {
			row.Background(ui.Transparent)
		}
		rowIndex++
	}})
}

func (a *App) effortSlider(c *ui.Context) {
	value := float64(effortIndex(a.effort))
	last := len(effortOptions) - 1
	const knobSize = 22
	slider := ui.SliderBase(c, &value, 0, float64(last)).Step(1).Size(152, 28).
		PaddingX(knobSize / 2).Label("推理强度")
	if slider.Changed() {
		a.effort = effortOptions[int(value)].value
		a.saveState()
	}
	slider.Tooltip("推理强度 · " + effortLabel(a.effort))
	slider.Draw(func(p *ui.Painter, r ui.Rect) {
		cy := r.Y + r.H/2
		track := ui.Rect{X: r.X, Y: cy - 9, W: r.W, H: 18}
		p.Fill(track, design.Field, 9)
		p.Stroke(track, design.Line, 9, 1)
		step := (r.W - knobSize) / float32(last)
		start := r.X + knobSize/2
		x := start + float32(value)*step
		p.Fill(ui.Rect{X: track.X, Y: track.Y, W: x - track.X, H: track.H}, design.Accent, 9)
		for i := int(value) + 1; i <= last; i++ {
			x := start + float32(i)*step
			p.Fill(ui.Rect{X: x - 1.5, Y: cy - 1.5, W: 3, H: 3}, design.Faint, 1.5)
		}
		knob := ui.Rect{X: x - knobSize/2, Y: cy - knobSize/2, W: knobSize, H: knobSize}
		p.Fill(knob, design.Surface, knobSize/2)
		p.Stroke(knob, design.LineStrong, knobSize/2, 1)
	})
}

func (a *App) sendButton(c *ui.Context) {
	active := a.current != nil && a.current.Active
	starting := a.current != nil && a.current.Loading && a.current.Info.ID == ""
	enabled := (strings.TrimSpace(a.draft) != "" || len(a.attachments) != 0) && a.cli != nil
	for _, command := range composerCommands {
		enabled = enabled || strings.TrimSpace(a.draft) == command.name
	}
	if active {
		kit.SendButton(c, false, true, a.interrupt)
		return
	}
	kit.SendButton(c, enabled && !starting, false, func() { a.submit(strings.TrimSpace(a.draft)) })
}

// submit sends text, keeping the composer in sync with keyboard submits.
func (a *App) submit(text string) {
	for _, command := range composerCommands {
		if text == command.name {
			a.runComposerCommand(command.name)
			return
		}
	}
	if text == "" && len(a.attachments) == 0 {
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
	label := shortModel(id)
	if strings.HasPrefix(label, "Gpt ") {
		return "GPT-" + strings.TrimPrefix(label, "Gpt ")
	}
	return label
}

var effortOptions = []struct{ value, label string }{
	{"minimal", "轻度"},
	{"low", "中"},
	{"medium", "高"},
	{"high", "极高"},
	{"xhigh", "Ultra"},
}

func effortLabel(v string) string {
	return effortOptions[effortIndex(v)].label
}

func trimZero(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "0"), ".")
}
