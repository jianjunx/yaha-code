package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// home lines up the project, prompt and shortcuts on one reading column.
func (a *App) home(c *ui.Context) {
	ui.Column(c).Fill().Background(design.Surface).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		width := a.contentWidth(c)
		ui.Column(c).Width(width).PaddingX(minf(28, width*.045)).Margin(0, 0, 32, 0).Children(func() {
			if a.conn == ConnFailed {
				a.errorBanner(c)
			}
			ui.Text(c, "开始新任务").AlignSelf(ui.Center).FontSize(design.SizeTitle).FontWeight(600).TextColor(design.Ink).Margin(0, 0, 24, 0)
			a.composerWithHeader(c, a.taskProjectBar)
			a.homeHints(c)
		})
	})
}

func (a *App) homeHints(c *ui.Context) {
	hint := func(key, label string) {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.Key(c, key)
			ui.Text(c, label).FontSize(design.SizeSM).TextColor(design.Ink2)
		})
	}
	ui.Row(c).Wrap().Justify(ui.Center).Gap(20).Margin(20, 0, 0, 0).AlignItems(ui.Center).Children(func() {
		hint("@", "引用文件")
		if a.agent != agentapi.KindDeepSeek {
			hint("$", "引用技能")
		}
		hint("/", "命令")
		hint(shortcutLabel("⌘K"), "搜索任务")
	})
}

// errorBanner explains a failed connection and offers a retry. When no
// engine is installed, show setup instructions for all supported engines.
func (a *App) errorBanner(c *ui.Context) {
	services := c.Services()
	title, retry := "无法连接 "+agentLabel(a.agent), "重试"
	if a.agent == agentapi.KindNone {
		title = "无法连接 Agent"
	}
	if a.engineMissing {
		title, retry = "安装一个 Agent 后即可开始", "已安装，重新检测"
	}
	card := ui.Column(c).Padding(12, 14).Radius(design.RadiusCard).Background(design.RedTint).
		Border(1, design.RedLine).FillWidth().Margin(0, 0, 18, 0).Gap(5)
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
		ui.Text(c, "未检测到可用引擎。任选一个安装，默认优先使用 Codex。").FontSize(11.5).TextColor(design.Muted)
		ui.Text(c, "Codex（需要 Node.js / npm）").FontSize(11.5).FontWeight(600).TextColor(design.Text)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "npm install -g @openai/codex").Font(design.Mono).FontSize(11.5).TextColor(design.Text).Selectable().Grow(1)
			kit.QuietButton(c, "复制安装命令", func() { services.WriteClipboard("npm install -g @openai/codex") })
		})
		ui.Text(c, "运行 codex，选择 Sign in with ChatGPT 登录。").FontSize(11.5).TextColor(design.Text).Selectable()
		ui.Text(c, "Claude Code（需要 Node.js / npm）").FontSize(11.5).FontWeight(600).TextColor(design.Text)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "npm install -g @anthropic-ai/claude-code").Font(design.Mono).FontSize(11.5).TextColor(design.Text).Selectable().Grow(1)
			kit.QuietButton(c, "复制安装命令", func() { services.WriteClipboard("npm install -g @anthropic-ai/claude-code") })
		})
		ui.Text(c, "运行 claude，按提示登录 Claude 账号。").FontSize(11.5).TextColor(design.Text).Selectable()
		ui.Text(c, "DeepSeek Harness（需要 Node.js / npm）").FontSize(11.5).FontWeight(600).TextColor(design.Text)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			const install = "npm install -g @deepseek-ai/dsh"
			ui.Text(c, install).Font(design.Mono).FontSize(11.5).TextColor(design.Text).Selectable().Grow(1)
			kit.QuietButton(c, "复制安装命令", func() { services.WriteClipboard(install) })
		})
		ui.Text(c, "配置 DSH 的 acp profile 或 DEEPSEEK_API_KEY 后重新检测。").FontSize(11.5).TextColor(design.Text).Selectable()
		ui.Row(c).Gap(10).Children(func() {
			kit.QuietButton(c, "DeepSeek 安装指南", func() { services.OpenURL("https://github.com/deepseek-ai/deepseek-harness") })
			kit.QuietButton(c, "Codex 安装指南", func() { services.OpenURL("https://developers.openai.com/codex/cli") })
			kit.QuietButton(c, "Claude Code 安装指南", func() { services.OpenURL("https://docs.claude.com/en/docs/claude-code/setup") })
		})
	})
}

const composerBarInset = 10

func composerContextBar(c *ui.Context) ui.Element {
	return ui.Row(c).AlignSelf(ui.Stretch).Margin(0, composerBarInset, -4, composerBarInset).
		AlignItems(ui.Center).Radius(design.RadiusCard, design.RadiusCard, 0, 0).Background(design.Inset)
}

func (a *App) composer(c *ui.Context) {
	a.composerWithHeader(c, nil)
}

func (a *App) composerWithHeader(c *ui.Context, header func(*ui.Context)) {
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
		Border(1, design.LineStrong).Background(design.Elevated).Clip()
	outer = design.Shadow(outer, 2)
	a.prepareComposer()
	if paths := outer.DroppedFiles(); len(paths) > 0 {
		for _, path := range paths {
			a.addAttachment(path)
		}
	}
	if dragged, ok := ui.Drop[treeDrag](outer); ok {
		a.addAttachment(dragged.path)
	}
	outer.Children(func() {
		if header != nil {
			header(c)
		}
		if hasDetachedAttachments(a.attachments) {
			ui.Row(c).Gap(6).Padding(8, 12, 0, 12).Wrap().Children(func() {
				for i, att := range a.attachments {
					if att.Inline {
						continue
					}
					index := i
					c.Key(index)
					a.imageThumbnail(c, messageAttachment{path: att.Path, name: att.Name}, att.Preview, 52, 40, "粘贴的图片", func() {
						a.removeAttachment(index)
					})
				}
			})
		}

		ui.Box(c).Padding(12, 12, 4, 12).Children(func() {
			ta := a.composerEditor(c)
			if ta.Focused() {
				outer.BorderColor(design.Focus)
			}
			if a.focusComposer {
				a.focusComposer = false
				ta.Focus()
			}
			a.composerPicker(c, ta)
		})

		ui.Row(c).Padding(4, 12, 12, 12).Gap(4).AlignItems(ui.Center).Children(func() {
			a.attachButton(c)
			a.composerBranchChip(c)
			a.permissionChip(c)
			if a.agent == dshKind {
				a.teamChip(c)
			}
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
	b := kit.IconButtonSized(c, kit.Plus, 28, 16, design.Muted, "添加文件或图片", nil).Label("添加文件或图片")
	services := c.Services()
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("选择文件或图片…").Chosen() {
			a.pickFiles(false)
		}
		if m.Item("粘贴剪贴板里的图片").Chosen() {
			if !a.pasteImage(services) {
				a.setNotice("剪贴板里没有图片")
			}
		}
	})
}

// pickFiles opens the system's file dialog.
func (a *App) pickFiles(replaceMention bool) {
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
	if len(paths) > 0 && replaceMention {
		a.selectComposerToken("@")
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

func (a *App) addAttachment(path string) {
	if path == "" {
		return
	}
	a.insertComposer(fileChipText(path))
	if isImagePath(path) && !slices.ContainsFunc(a.attachments, func(att Attachment) bool { return att.Inline && att.Path == path }) {
		a.attachments = append(a.attachments, Attachment{Path: path, Name: filepath.Base(path), Image: true, Inline: true})
	}
}

func hasDetachedAttachments(attachments []Attachment) bool {
	return slices.ContainsFunc(attachments, func(att Attachment) bool { return !att.Inline })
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

// Keep image permission for in-editor undo, but only save or send images
// still referenced by the draft.
func (a *App) draftAttachments() []Attachment {
	attachments := slices.Clone(a.attachments)
	return slices.DeleteFunc(attachments, func(att Attachment) bool {
		if !att.Inline {
			return false
		}
		return !slices.ContainsFunc(a.composition.parse(a.draft), func(chip composerChip) bool { return chip.kind == "file" && chip.target == att.Path })
	})
}

func (a *App) attachmentImages() []string {
	var out []string
	for _, att := range a.draftAttachments() {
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

func composerMenuButton(c *ui.Context) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(8).Gap(5).AlignItems(ui.Center).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
	return kit.Hover(b, ui.Transparent, design.Hover, design.Hover2)
}

func (a *App) permissionChip(c *ui.Context) {
	// Engines ask differently: Codex has a policy pair, Claude Code
	// has its own enum, so the chip says what the picked engine will do.
	label := "自定义权限"
	if a.agent == dshKind {
		label = dshPermission(a.dshMode).label
	} else if a.agent == agentapi.KindClaude {
		label = claudeModeLabel(a.claudeMode)
	} else {
		switch {
		case a.sandbox == "danger-full-access" && a.approvalPolicy == "never":
			label = "完全访问"
		case a.sandbox == "workspace-write" && a.approvalPolicy == "on-request":
			label = "请求批准"
			if a.approvalReviewer == "auto_review" || a.approvalReviewer == "guardian_subagent" {
				label = "帮我批准"
			}
		}
	}
	b := composerMenuButton(c)
	b.Children(func() {
		ui.Text(c, label).FontSize(design.SizeSM).TextColor(design.Ink2).SingleLine()
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	if a.agent == dshKind {
		b.Tooltip(dshPermission(a.dshMode).hint + " · 下次发送时生效")
	}
	b.Label("权限模式").PopoverMenuButton(func(m *ui.Menu) {
		if a.agent == dshKind {
			for _, mode := range dshPermissions {
				if m.Item(mode.label).Checked(mode.value == a.dshMode).Chosen() {
					a.selectDSHPermission(mode.value)
				}
			}
			return
		}
		if a.agent == agentapi.KindClaude {
			for _, mode := range claudeModes {
				mode := mode
				if m.Item(mode.label).Checked(label == mode.label).Chosen() {
					a.claudeMode = mode.value
					a.saveState()
				}
			}
			return
		}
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

type dshPermissionMode struct{ value, label, hint string }

var dshPermissions = []dshPermissionMode{
	{"workspace-write", "请求批准", "允许写入工作区，超出范围时请求批准"},
	{"inherit", "跟随 DSH", "使用 Harness 原生权限配置"},
	{"read-only", "只读", "仅允许读取，超出范围时请求批准"},
	{"danger-full-access", "完全访问", "关闭沙箱，执行操作时不再请求批准"},
}

func dshPermission(value string) dshPermissionMode {
	for _, mode := range dshPermissions {
		if mode.value == value {
			return mode
		}
	}
	return dshPermissions[0]
}

func (a *App) selectDSHPermission(value string) {
	if a.dshConfirming || value == a.dshMode {
		return
	}
	if value != "danger-full-access" {
		a.dshMode = dshPermission(value).value
		a.saveState()
		return
	}
	root := a.cwd
	a.dshConfirming = true
	go func() {
		reply, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageWarning, Title: "允许 DeepSeek Harness 完全访问？",
			Message: "此项目中的 DeepSeek Harness 可以在工作区外修改文件、执行命令，无需再次批准。此选择将保存在项目设置中。\n\n" + root,
			Buttons: []string{"取消", "允许完全访问"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
		})
		a.update(func() {
			a.dshConfirming = false
			if err != nil {
				a.setNotice("无法确认权限，已保留原设置")
				return
			}
			if reply.Button == 1 && root == a.cwd {
				a.dshMode = value
				a.saveState()
			}
		})
	}()
}

// claudeModes are Claude Code's own permission modes, named as the CLI names
// them: it asks per tool, auto-accepts edits, plans read-only, or bypasses.
var claudeModes = []struct{ value, label, hint string }{
	{"default", "逐项询问", "每条命令和改动都先问你"},
	{"acceptEdits", "自动接受编辑", "文件改动直接生效，命令仍要你批准"},
	{"plan", "计划模式", "只读：先给方案，不动手"},
	{"bypassPermissions", "完全访问", "不再询问，直接执行"},
}

func claudeModeLabel(value string) string {
	for _, mode := range claudeModes {
		if mode.value == value {
			return mode.label
		}
	}
	return claudeModes[0].label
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
	models := a.visibleModels(a.agent, a.models)
	choice := a.choiceFor(a.agent)
	if a.agent == dshKind {
		choice = choice.dshDefault(models)
	}
	_, selected := choice.efforts(a.agent, models)
	effortText := a.effortLabel(selected)
	b := composerMenuButton(c)
	b.Children(func() {
		label := modelLabel(a.model)
		if a.agent == agentapi.KindDeepSeek {
			label = "DSH 默认模型"
			if choice.Model != "" {
				label = displayModelID(dshKind, choice.Model)
			}
		}
		for _, m := range models {
			if m.Model == choice.Model {
				if m.DisplayName != "" {
					label = m.DisplayName
				} else if a.agent == dshKind {
					label = displayModelID(dshKind, m.Model)
				}
				break
			}
		}
		ui.Text(c, strings.TrimSpace(label+" "+effortText)).MaxWidth(220).Ellipsis("…").FontSize(design.SizeSM).TextColor(design.Ink2).SingleLine()
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	b.Label("选择模型")
	rowIndex := 0
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, mo := range models {
			label := mo.DisplayName
			if label == "" {
				label = mo.Model
			}
			item := m.Item(label)
			if choice.Model == mo.Model {
				item.Content(func(content ui.MenuItemContent) {
					ui.Row(content.Context).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(content.Context, label).TextColor(content.Text).SingleLine()
						ui.Text(content.Context, effortText).TextColor(content.Muted).SingleLine()
						ui.Spacer(content.Context).Grow(1)
						ui.Icon(content.Context, kit.Check).FontSize(13).TextColor(content.Text).Shrink(0)
					})
				})
			}
			if item.Chosen() {
				a.setChoice(a.agent, models, engineChoice{Model: mo.Model, Effort: a.effort})
			}
		}
		if a.agent == agentapi.KindDeepSeek && len(models) == 0 {
			m.Item("首次发送后读取 DSH 模型列表").Disabled(true)
			return
		}
		if a.agent == dshKind {
			opts, current := choice.efforts(dshKind, models)
			if len(opts) > 1 {
				m.Separator()
				for _, level := range opts {
					if m.Item("思考 · " + engineEffortLabel(dshKind, level)).Checked(level == current).Chosen() {
						choice.Effort = level
						a.setChoice(dshKind, models, choice)
					}
				}
			}
			return
		}
		if opts, _ := a.modelEfforts(); len(opts) < 2 {
			return
		}
		if len(models) > 0 {
			m.Separator()
		}
		m.Item("推理强度").Content(func(content ui.MenuItemContent) {
			a.effortSlider(content.Context, a.agent, models, a.choiceFor(a.agent))
		})
	}, ui.PopoverMenuButtonOptions{Item: func(row ui.Element) {
		// The slider follows the model rows. Separators do not call Item.
		if a.agent != dshKind && rowIndex == len(models) {
			row.Background(ui.Transparent)
		}
		rowIndex++
	}})
}

func (a *App) effortSlider(c *ui.Context, kind agentapi.Kind, models []codex.Model, choice engineChoice) {
	options, selected := choice.efforts(kind, models)
	last := len(options) - 1
	if last < 1 {
		return
	}
	value := float64(slices.Index(options, selected))
	const knobSize = 22
	slider := ui.SliderBase(c, &value, 0, float64(last)).Step(1).Size(152, 28).
		PaddingX(knobSize / 2).Label("推理强度")
	if slider.Changed() {
		choice.Effort = options[int(value)]
		a.setChoice(kind, models, choice)
	}
	slider.Tooltip("推理强度 · " + engineEffortLabel(kind, options[int(value)]))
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
	enabled := (strings.TrimSpace(a.draft) != "" || hasDetachedAttachments(a.attachments)) && a.cli != nil
	enabled = enabled || composerCommandName(strings.TrimSpace(a.draft)) != ""
	if active && !unavailable {
		kit.SendButton(c, false, true, a.interrupt)
		return
	}
	kit.SendButton(c, enabled && !unavailable && !a.gitCheckoutBusy, false, func() { a.submit(strings.TrimSpace(a.draft)) })
}

// submit sends text, keeping the composer in sync with keyboard submits.
func (a *App) submit(text string) {
	if command := composerCommandName(text); command != "" {
		a.runComposerCommand(command)
		return
	}
	if text == "" && !hasDetachedAttachments(a.attachments) {
		return
	}
	a.draft = text
	a.send()
}

func modelLabel(id string) string {
	if id == "" {
		return "默认"
	}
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
	if a.agent == dshKind {
		models := a.visibleModels(dshKind, a.models)
		return a.choiceFor(dshKind).dshDefault(models).efforts(dshKind, models)
	}
	return a.choiceFor(a.agent).efforts(a.agent, a.models)
}

func (choice engineChoice) efforts(kind agentapi.Kind, models []codex.Model) ([]string, string) {
	options := []string{"low", "medium", "high", "xhigh", "max"}
	defaultEffort := "medium"
	if kind == agentapi.KindDeepSeek {
		options = nil
		defaultEffort = ""
	}
	for _, model := range models {
		if model.Model != choice.Model || len(model.Efforts) == 0 {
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
	if len(options) == 0 {
		return nil, ""
	}
	selected := choice.Effort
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

// effortLabel names the picked effort. The two engines share the ladder's
// names, but Claude Code stops at "max", where Codex says Ultra.
func (a *App) effortLabel(v string) string {
	if v == "" {
		return ""
	}
	return engineEffortLabel(a.agent, v)
}

func engineEffortLabel(kind agentapi.Kind, v string) string {
	if kind == dshKind && v == "minimal" {
		return "极低"
	}
	if kind == dshKind && v == "" {
		return "默认"
	}
	if kind == agentapi.KindDeepSeek && v == "off" {
		return "关闭"
	}
	if (kind == agentapi.KindClaude || kind == agentapi.KindDeepSeek) && v == "max" {
		return "最高"
	}
	return effortLabel(v)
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
