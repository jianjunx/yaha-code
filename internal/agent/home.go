package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
			ui.Box(c).Height(8)
			ui.Text(c, "Let's cook, "+a.greetingName()).FontSize(35).FontWeight(600).
				TextColor(design.Ink).TextAlign(ui.Center).LetterSpacing(-1.1)
			ui.Text(c, "一个项目，一个任务，剩下的交给 Codex。").
				FontSize(13).TextColor(design.Muted).TextAlign(ui.Center).Margin(8, 0, 0, 0)
			ui.Box(c).Height(32)
			ui.Column(c).Width(a.homeWidth(c)).Children(func() {
				a.taskProjectBar(c)
				a.composer(c)
			})
			ui.Box(c).Height(16)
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
			ui.Text(c, label).FontSize(11.5).TextColor(design.Ink2)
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
	services := c.Services()
	title, retry := "无法连接 Codex", "重试"
	if a.engineMissing {
		title, retry = "安装 Codex 后即可开始", "已安装，重新检测"
	}
	card := ui.Column(c).Padding(12, 14).Radius(design.RadiusCard).Background(design.RedTint).
		Border(1, design.RedLine).Width(a.homeWidth(c)).Margin(0, 0, 18, 0).Gap(5)
	card = design.Shadow(card, 2)
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, kit.Alert).FontSize(13).TextColor(design.Red)
			ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(design.Text).Grow(1)
			kit.SecondaryButton(c, retry, func() {
				a.errText = ""
				a.engineMissing = false
				a.conn = ConnConnecting
				a.connect()
			})
		})
		if !a.engineMissing {
			ui.Text(c, a.errText).FontSize(11.5).TextColor(design.Muted).MaxLines(3).Selectable()
			return
		}
		ui.Text(c, "未找到 ChatGPT 内置引擎或 Codex CLI。请在终端完成以下步骤：").FontSize(11.5).TextColor(design.Muted)
		ui.Text(c, "1. 安装 Codex CLI（需要先安装 Node.js / npm）").FontSize(11.5).TextColor(design.Text)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "npm install -g @openai/codex").Font(design.Mono).FontSize(11.5).TextColor(design.Text).Selectable().Grow(1)
			kit.QuietButton(c, "复制安装命令", func() { services.WriteClipboard("npm install -g @openai/codex") })
		})
		ui.Text(c, "2. 运行 codex，选择 Sign in with ChatGPT 登录。").FontSize(11.5).TextColor(design.Text).Selectable()
		ui.Text(c, "3. 回到这里，点击「已安装，重新检测」。").FontSize(11.5).TextColor(design.Text)
		kit.QuietButton(c, "打开官方安装指南（含其他安装方式）", func() {
			services.OpenURL("https://developers.openai.com/codex/cli")
		})
	})
}

const composerBarInset = 10

func composerContextBar(c *ui.Context) ui.Element {
	return ui.Row(c).AlignSelf(ui.Stretch).Margin(0, composerBarInset, -4, composerBarInset).
		AlignItems(ui.Center).Radius(design.RadiusCard, design.RadiusCard, 0, 0).Background(design.Inset)
}

// composer gives its floating outline an opaque fill so it masks only its own bounds.
func (a *App) composer(c *ui.Context) {
	if a.win != nil {
		if a.mentionIndex.root != a.workdir() || a.mentionIndex.loaded.IsZero() {
			a.ensureMentionIndex()
		}
		thread := ""
		if a.current != nil {
			thread = a.current.Info.ID
		}
		if a.conn == ConnReady && a.cli != nil && (a.dollars.root != a.workdir() || a.dollars.thread != thread || (a.dollars.loaded.IsZero() && !a.dollars.failed)) {
			a.ensureDollarCatalog()
		}
	}
	outer := ui.Column(c).Key("composer:"+projectKey(a.cwd)).Radius(design.RadiusCard).
		Border(1, design.LineStrong).Background(design.Surface).Clip()
	if paths := outer.DroppedFiles(); len(paths) > 0 {
		for _, path := range paths {
			a.addAttachment(path)
		}
	}
	if dragged, ok := ui.Drop[treeDrag](outer); ok {
		a.addAttachment(dragged.path)
	}
	outer.Children(func() {
		if len(a.attachments) > 0 {
			ui.Row(c).Gap(6).Padding(8, 12, 0, 12).Wrap().Children(func() {
				for i, att := range a.attachments {
					index := i
					if att.Preview != nil {
						a.imageAttachment(c, att, index)
						continue
					}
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

		ui.Box(c).Padding(14, 16, 4, 16).Children(func() {
			ta := ui.TextAreaBase(c, &a.draft).Placeholder("描述你要做的事，/ 指令，@ 引用文件，$ 引用技能").
				Lines(3, 8).FontSize(13.5).TextColor(design.Text).
				PlaceholderColor(design.Faint).WidthPercent(100).MinHeight(26)
			ta.Label("描述你要做的事")
			ta.OnChange(func() {
				a.pickerIndex = 0
				a.pickerReveal = true
				a.pickerOpen = len(a.composerOptions(a.draft)) > 0
				a.searchMention()
				a.updateDollarPicker()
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

		ui.Row(c).Padding(4, 10, 10, 10).Gap(2).AlignItems(ui.Center).Children(func() {
			a.attachButton(c)
			a.permissionChip(c)
			a.hookChip(c)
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
	preview, err := ui.DecodeBitmapScaled(data, 512)
	if err != nil {
		a.setNotice("无法预览剪贴板图片：" + err.Error())
		return true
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
	a.attachments = append(a.attachments, Attachment{Path: f.Name(), Name: "粘贴的图片", Image: true, Preview: preview})
	return true
}

func (a *App) imageAttachment(c *ui.Context, att Attachment, index int) {
	ui.Row(c).Gap(2).AlignItems(ui.Start).Children(func() {
		imageThumbnail(c, att.Preview, 52, 40, "粘贴的图片")
		kit.IconButtonSized(c, kit.X, 16, 9, design.Ink3, "移除", func() {
			a.removeAttachment(index)
		})
	})
}

func imageThumbnail(c *ui.Context, bitmap *ui.Bitmap, width, height float32, label string) {
	thumb := ui.Image(c, bitmap).Size(width, height).Fit(ui.Cover).
		Radius(design.RadiusControl).Border(1, design.Line).Clip().Label(label)
	ui.TooltipBase(c, thumb, func(tip ui.Element) {
		tip.Radius(design.RadiusCard).Background(design.Surface).Border(1, design.Line).Padding(4)
		design.Shadow(tip, 3)
		w, h := ui.ImageSize(bitmap)
		scale := minf(minf(340/w, 240/h), 1)
		tip.Children(func() {
			ui.Image(c, bitmap).Size(w*scale, h*scale).Fit(ui.Contain).
				Radius(design.RadiusChip).Clip().Label("图片预览")
		})
	})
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
		ui.Text(c, modelLabel(a.model)+" "+effortLabel(a.selectedEffort())).FontSize(11.5).TextColor(design.Ink2).SingleLine()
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
						ui.Text(content.Context, effortLabel(a.selectedEffort())).TextColor(content.Muted).SingleLine()
						ui.Spacer(content.Context).Grow(1)
						ui.Icon(content.Context, kit.Check).FontSize(13).TextColor(content.Text).Shrink(0)
					})
				})
			}
			if item.Chosen() {
				a.model = mo.Model
				a.effort = a.selectedEffort()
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
	options, selected := a.modelEfforts()
	last := len(options) - 1
	if last < 1 {
		return
	}
	value := float64(slices.Index(options, selected))
	const knobSize = 22
	slider := ui.SliderBase(c, &value, 0, float64(last)).Step(1).Size(152, 28).
		PaddingX(knobSize / 2).Label("推理强度")
	if slider.Changed() {
		a.effort = options[int(value)]
		a.saveState()
	}
	slider.Tooltip("推理强度 · " + effortLabel(options[int(value)]))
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
	unavailable := a.current != nil && (a.current.Loading || a.current.WriterBusy)
	enabled := (strings.TrimSpace(a.draft) != "" || len(a.attachments) != 0) && a.cli != nil
	for _, command := range composerCommands {
		enabled = enabled || strings.TrimSpace(a.draft) == command.name
	}
	if active && !unavailable {
		kit.SendButton(c, false, true, a.interrupt)
		return
	}
	kit.SendButton(c, enabled && !unavailable && !a.gitCheckoutBusy, false, func() { a.submit(strings.TrimSpace(a.draft)) })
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

func (a *App) modelEfforts() ([]string, string) {
	options := []string{"low", "medium", "high", "xhigh", "max"}
	defaultEffort := "medium"
	for _, model := range a.models {
		if model.Model != a.model || len(model.Efforts) == 0 {
			continue
		}
		options = make([]string, 0, len(model.Efforts))
		for _, effort := range model.Efforts {
			options = append(options, effort.Effort)
		}
		if slices.Contains(options, "max") {
			// Keep a single Ultra stop when the catalog also advertises ultra.
			options = slices.DeleteFunc(options, func(effort string) bool { return effort == "ultra" })
		}
		defaultEffort = model.DefaultEffort
		break
	}
	selected := a.effort
	if selected == "minimal" && !slices.Contains(options, selected) && slices.Contains(options, "low") {
		selected = "low"
	}
	if selected == "ultra" && slices.Contains(options, "max") {
		selected = "max"
	}
	if !slices.Contains(options, selected) {
		selected = defaultEffort
	}
	if !slices.Contains(options, selected) {
		selected = options[0]
	}
	return options, selected
}

func (a *App) selectedEffort() string {
	_, selected := a.modelEfforts()
	return selected
}

func effortLabel(v string) string {
	switch v {
	case "minimal", "low":
		return "轻度"
	case "medium":
		return "中"
	case "high":
		return "高"
	case "xhigh":
		return "极高"
	case "max", "ultra":
		return "Ultra"
	case "none":
		return "关闭"
	default:
		return v
	}
}

func trimZero(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "0"), ".")
}
