package agent

import (
	"cmp"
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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// home lines up the project, prompt and shortcuts on one reading column.
func (a *App) home() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(design.Surface), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		width := a.contentWidth()

		ui.Column().Style(style.Width(width), style.Padding(0, minf(28, width*.045), 0, minf(28, width*.045)), style.Margin(0, 0, 32, 0)).Children(func() {
			if a.conn == ConnFailed {
				a.errorBanner()
			}
			ui.Text("开始新任务").Style(style.AlignSelf(style.Center), style.FontSize(design.SizeTitle), style.FontWeight(600), style.TextColor(design.Ink), style.Margin(0, 0, 24, 0))
			a.composerWithHeader(a.taskProjectBar)
			a.homeHints()
		})
	})
}

func (a *App) homeHints() {
	hint := func(key, label string) {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			kit.Key(key)
			ui.Text(label).Style(style.FontSize(design.SizeSM), style.TextColor(design.Ink2))
		})
	}
	ui.Row().Style(style.Wrap(true), style.Justify(style.Center), style.Gap(20), style.Margin(20, 0, 0, 0), style.Align(style.Center)).Children(func() {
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
func (a *App) errorBanner() {
	services := ui.Current()
	title, retry := "无法连接 "+agentLabel(a.agent), "重试"
	if a.agent == agentapi.KindNone {
		title = "无法连接 Agent"
	}
	if a.engineMissing {
		title, retry = "安装一个 Agent 后即可开始", "已安装，重新检测"
	}
	card := ui.Column().Style(style.Padding(12, 14), style.Radius(design.RadiusCard), style.Background(design.RedTint), style.BorderWidth(1), style.BorderColor(design.RedLine), style.Width(style.Fill), style.Margin(0, 0, 18, 0), style.Gap(5))
	card = design.Shadow(card, 2)
	card.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(kit.Alert).Style(style.FontSize(13), style.TextColor(design.Red))
			ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(design.Text), style.Grow(1))
			kit.SecondaryButton(retry, a.action(func() {
				a.errText = ""
				a.engineMissing = false
				a.conn = ConnConnecting
				a.connect()
			}))
		})

		if !a.engineMissing {
			ui.Text(a.errText).Style(style.FontSize(11.5), style.TextColor(design.Muted), style.MaxLines(3)).Selectable()
			return
		}
		ui.Text("未检测到可用引擎。任选一个安装，默认优先使用 Codex。").Style(style.FontSize(11.5), style.TextColor(design.Muted))
		ui.Text("Codex（需要 Node.js / npm）").Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(design.Text))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("npm install -g @openai/codex").Style(style.Font(design.Mono), style.FontSize(11.5), style.TextColor(design.Text), style.Grow(1)).Selectable()
			kit.QuietButton("复制安装命令", a.action(func() { services.WriteClipboard("npm install -g @openai/codex") }))
		})
		ui.Text("运行 codex，选择 Sign in with ChatGPT 登录。").Style(style.FontSize(11.5), style.TextColor(design.Text)).Selectable()
		ui.Text("Claude Code（需要 Node.js / npm）").Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(design.Text))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("npm install -g @anthropic-ai/claude-code").Style(style.Font(design.Mono), style.FontSize(11.5), style.TextColor(design.Text), style.Grow(1)).Selectable()
			kit.QuietButton("复制安装命令", a.action(func() { services.WriteClipboard("npm install -g @anthropic-ai/claude-code") }))
		})
		ui.Text("运行 claude，按提示登录 Claude 账号。").Style(style.FontSize(11.5), style.TextColor(design.Text)).Selectable()
		ui.Text("DeepSeek Harness（需要 Node.js / npm）").Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(design.Text))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			const install = "npm install -g @deepseek-ai/dsh"
			ui.Text(install).Style(style.Font(design.Mono), style.FontSize(11.5), style.TextColor(design.Text), style.Grow(1)).Selectable()
			kit.QuietButton("复制安装命令", a.action(func() { services.WriteClipboard(install) }))
		})
		ui.Text("配置 DSH 的 acp profile 或 DEEPSEEK_API_KEY 后重新检测。").Style(style.FontSize(11.5), style.TextColor(design.Text)).Selectable()
		ui.Row().Style(style.Gap(10)).Children(func() {
			kit.QuietButton("DeepSeek 安装指南", a.action(func() { services.OpenURL("https://github.com/deepseek-ai/deepseek-harness") }))
			kit.QuietButton("Codex 安装指南", a.action(func() { services.OpenURL("https://developers.openai.com/codex/cli") }))
			kit.QuietButton("Claude Code 安装指南", a.action(func() { services.OpenURL("https://docs.claude.com/en/docs/claude-code/setup") }))
		})
	})
}

const composerBarInset = 10

func composerContextBar() ui.Element {
	return ui.Row().Style(style.AlignSelf(style.Stretch), style.Margin(0, composerBarInset, -4, composerBarInset), style.Align(style.Center), style.Background(design.Inset), style.Radius(design.RadiusCard, design.RadiusCard, 0, 0))
}

func (a *App) composer() {
	a.composerWithHeader(nil)
}

func (a *App) composerWithHeader(header func()) {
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
	outer := ui.Column().Key("composer:"+projectKey(a.cwd)).Style(style.Radius(design.RadiusCard), style.BorderWidth(1), style.BorderColor(design.LineStrong), style.Background(design.Elevated), style.Overflow(style.Clip))
	outer = design.Shadow(outer, 2)
	a.prepareComposer()

	outer.OnFileDrop(func(paths []string) {
		for _, path := range paths {
			a.addAttachment(path)
		}
		a.refresh()
	})
	outer.OnDrop(func(dragged treeDrag, _ ui.Point) { a.addAttachment(dragged.path); a.refresh() })
	outer.Children(func() {
		if header != nil {
			header()
		}

		if hasDetachedAttachments(a.attachments) {
			ui.Row().Style(style.Gap(6), style.Padding(8, 12, 0, 12), style.Wrap(true)).Children(func() {
				for i, att := range a.attachments {
					if att.Inline {
						continue
					}
					index := i

					a.imageThumbnail(messageAttachment{path: att.Path, name: att.Name}, att.Preview, 52, 40, "粘贴的图片", func() {
						a.removeAttachment(index)
					})
				}
			})
		}

		ui.Box().Style(style.Padding(12, 12, 4, 12)).Children(func() {
			ta := a.composerEditor()
			a.live.prediction.show(a.predictionPreview)
			outer.Style(style.FocusWithin(style.BorderColor(design.Focus)))
			if a.focusComposer {
				a.focusComposer = false

				ta.Focus()
			}
			ui.Dynamic(func() { a.trackComposer(); a.live.suggestions.read(); a.composerPicker(ta) })
		})

		ui.Row().Style(style.Padding(4, 12, 12, 12), style.Gap(4), style.Align(style.Center)).Children(func() {
			a.attachButton()
			a.live.git.show(a.composerBranchChip)
			a.permissionChip()
			if a.agent == dshKind {
				a.teamChip()
			}
			a.live.hooks.show(a.hookChip)
			ui.Spacer().Style(style.Grow(1))
			a.live.turn.show(a.modelChip)
			ui.Box().Style(style.Width(4))
			ui.Dynamic(func() { a.trackComposer(); a.live.turn.read(); a.sendButton() })
		})
	})
}

// attachButton adds pictures and files to the next message, from the file
// dialog or the clipboard.
func (a *App) attachButton() {
	b := kit.IconButtonSized(kit.Plus, 28, 16, design.Muted, "添加文件或图片", nil).Label("添加文件或图片")

	services := ui.Current()
	b.PopoverMenuButton(func(m *ui.Menu) {
		m.Item("选择文件或图片…").OnClick(a.action(func() {
			a.pickFiles(false)
		}))
		m.Item("粘贴剪贴板里的图片").OnClick(a.action(func() {
			if !a.pasteImage(services) {
				a.setNotice("剪贴板里没有图片")
			}
		}))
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
func (a *App) pasteImage(services *ui.Context) bool {
	var data []byte
	for _, item := range services.Clipboard().Data(transfer.PNG).Items() {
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
	a.dismissPrediction()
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

func composerMenuButton() ui.Element {
	b := ui.ButtonBase().Style(style.Height(28), style.Padding(0, 8, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(design.RadiusChip), style.Cursor(style.CursorPointer))
	return kit.Hover(b, style.Transparent, design.Hover, design.Hover2)
}

func (a *App) permissionChip() {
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
	b := composerMenuButton()
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(design.SizeSM), style.TextColor(design.Ink2), style.SingleLine(true))
		ui.Icon(kit.ChevronDown).Style(style.FontSize(10), style.TextColor(design.Faint))
	})
	if a.agent == dshKind {
		b.Tooltip(dshPermission(a.dshMode).hint + " · 下次发送时生效")
	}
	b.Label("权限模式").PopoverMenuButton(func(m *ui.Menu) {
		if a.agent == dshKind {
			for _, mode := range dshPermissions {
				m.Item(mode.label).Checked(mode.value == a.dshMode).OnClick(a.action(func() {
					a.selectDSHPermission(mode.value)
				}))
			}
			return
		}
		if a.agent == agentapi.KindClaude {
			for _, mode := range claudeModes {
				mode := mode

				m.Item(mode.label).Checked(label == mode.label).OnClick(a.action(func() {
					a.claudeMode = mode.value
					a.saveState()
				}))
			}
			return
		}
		for _, mode := range []struct{ label, approval, reviewer, sandbox string }{
			{"请求批准", "on-request", "user", "workspace-write"},
			{"帮我批准", "on-request", "auto_review", "workspace-write"},
			{"完全访问", "never", "user", "danger-full-access"},
		} {
			m.Item(mode.label).Checked(label == mode.label).OnClick(a.action(func() {
				a.approvalPolicy, a.approvalReviewer, a.sandbox = mode.approval, mode.reviewer, mode.sandbox
				a.saveState()
			}))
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

// codexTiers keeps the displayed speed and the next request in sync. An
// explicit project choice takes precedence over config and catalog defaults.
func (a *App) codexTiers() (fast, selected string) {
	if a.agent != agentapi.KindCodex {
		return "", ""
	}
	for _, m := range a.models {
		if m.Model != a.model {
			continue
		}
		fast = m.FastTier()
		if fast == "" {
			break
		}
		speed := cmp.Or(a.codexSpeed, a.engineInfos[a.agent].cfg.ServiceTier, m.DefaultServiceTier)
		switch speed {
		case "fast", "priority", fast:
			return fast, fast
		case "default":
			return fast, "default"
		}
		return fast, ""
	}
	return "", ""
}

func (a *App) modelChip() {
	models := a.visibleModels(a.agent, a.models)
	choice := a.choiceFor(a.agent)
	if a.agent == dshKind {
		choice = choice.dshDefault(models)
	}
	options, selected := choice.efforts(a.agent, models)
	effortText := a.effortLabel(selected)
	if a.agent == dshKind && len(options) > 1 {
		effortText = engineEffortLabel(dshKind, selected)
	}
	effort := ui.NewSignal(effortText)
	fastTier, selectedTier := a.codexTiers()
	fast := ui.NewSignal(fastTier != "" && selectedTier == fastTier)
	b := composerMenuButton()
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
		ui.Show(fast, func() {
			ui.Icon(kit.BoltFilled).Label("高速模式已开启").Style(style.FontSize(14), style.TextColor(design.Ink2), style.NoShrink(true))
		})
		ui.Text(func() string { return strings.TrimSpace(label + " " + effort.Get()) }).Style(style.MaxWidth(220), style.Ellipsis("…"), style.FontSize(design.SizeSM), style.TextColor(design.Ink2), style.SingleLine(true))
		ui.Icon(kit.ChevronDown).Style(style.FontSize(10), style.TextColor(design.Faint))
	})
	b.Label("选择模型")
	// Menu items consume presses on their content. A popover allows the
	// slider to keep keyboard focus and pointer capture while it is dragged.
	open := ui.NewSignal(false)
	b.OnClick(func() { open.Set(!open.Peek()) })
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(style.Width(252), style.Padding(6), style.Gap(4))
		design.Popover(panel)
		ui.ScrollView().Style(style.MaxHeight(280)).FocusGroup(ui.Vertical).Children(func() {
			for i, mo := range models {
				label := mo.DisplayName
				if label == "" {
					label = mo.Model
				}
				selected := choice.Model == mo.Model
				row := ui.ButtonBase().Style(style.Width(style.Fill), style.Height(30), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Radius(design.RadiusControl), style.Cursor(style.CursorPointer)).Label(label).AccessSelected(selected)
				hoverSurface(row, style.Transparent, design.Hover, design.Hover2)
				if selected || (choice.Model == "" && i == 0) {
					row.AutoFocus()
				}
				row.Children(func() {
					ui.Text(label).Style(style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(design.Ink))
					if selected {
						ui.Text(effort).Style(style.TextColor(design.Ink2), style.NoShrink(true))
						ui.Icon(kit.Check).Style(style.FontSize(13), style.TextColor(design.Ink), style.NoShrink(true))
					}
				})
				row.OnClick(func() {
					open.Set(false)
					a.setChoice(a.agent, models, engineChoice{Model: mo.Model, Effort: a.effort})
					a.refresh()
				})
			}
			if a.agent == agentapi.KindDeepSeek && len(models) == 0 {
				ui.Text("首次发送后读取 DSH 模型列表").Style(style.TextColor(design.Ink3))
			}
		})
		if len(options) > 1 || fastTier != "" {
			if len(models) > 0 {
				kit.Hairline()
			}
			ui.Row().Style(style.Width(style.Fill), style.Height(28), style.Justify(style.Center)).Children(func() {
				if fastTier != "" {
					// Keep the slider centered across models with and without Fast.
					bolt := kit.IconSwitch(fast, kit.Bolt, kit.BoltFilled).Label("高速模式").
						Style(style.Position(style.Absolute), style.Left(4), style.Top(0))
					bolt.Tooltip(func() string {
						if fast.Get() {
							return "关闭高速模式"
						}
						return "开启高速模式（消耗更多额度）"
					}).OnChange(func() {
						a.codexSpeed = "default"
						if fast.Peek() {
							a.codexSpeed = "fast"
						}
						a.saveState()
					})
				}
				// Reopening the popover must reflect edits made by its previous slider.
				choice.Effort = a.effort
				a.effortSlider(a.agent, models, choice, effort)
			})
		}
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6})
}

func (a *App) effortSlider(kind agentapi.Kind, models []codex.Model, choice engineChoice, effort *ui.Signal[string]) {
	options, selected := choice.efforts(kind, models)
	last := len(options) - 1
	if last < 1 {
		return
	}
	level := ui.NewSignal(float64(max(0, slices.Index(options, selected))))
	const knobSize = 22

	slider := ui.SliderBase(level, 0, float64(last), ui.SliderOptions{Step: 1}).Style(style.Width(152), style.Height(28), style.Padding(0, knobSize/2, 0, knobSize/2)).Label("推理强度")

	slider.OnChange(func() {
		choice.Effort = options[int(level.Peek())]
		effort.Set(engineEffortLabel(kind, choice.Effort))
		a.setChoice(kind, models, choice)
		slider.Repaint()
	})
	slider.Tooltip(func() string { return "推理强度 · " + effort.Get() })
	slider.Draw(func(p *ui.Painter, r ui.Rect) {
		value := level.Peek()
		cy := r.Y + r.H/2
		track := ui.Rect{X: r.X, Y: cy - 9, W: r.W, H: 18}
		p.Fill(track, design.Field, 9)
		p.Border(track, design.Line, 1, 9)
		step := (r.W - knobSize) / float32(last)
		start := r.X + knobSize/2
		x := start + float32(value)*step
		// At the first stop a short fill would protrude around the circular knob.
		if value > 0 {
			p.Fill(ui.Rect{X: track.X, Y: track.Y, W: x - track.X, H: track.H}, design.Accent, 9)
		}
		for i := int(value) + 1; i <= last; i++ {
			x := start + float32(i)*step
			p.Fill(ui.Rect{X: x - 1.5, Y: cy - 1.5, W: 3, H: 3}, design.Faint, 1.5)
		}
		knob := ui.Rect{X: x - knobSize/2, Y: cy - knobSize/2, W: knobSize, H: knobSize}
		p.Fill(knob, design.Surface, knobSize/2)
		p.Border(knob, design.LineStrong, 1, knobSize/2)
	})
}

func (a *App) sendButton() {
	active := a.current != nil && a.current.Active
	unavailable := a.current != nil && (a.current.Loading || a.current.WriterBusy)
	enabled := (strings.TrimSpace(a.draft) != "" || hasDetachedAttachments(a.attachments)) && a.cli != nil
	enabled = enabled || composerCommandName(strings.TrimSpace(a.draft)) != ""
	if active && !unavailable {
		kit.SendButton(false, true, a.action(a.interrupt))
		return
	}
	kit.SendButton(enabled && !unavailable && !a.gitCheckoutBusy, false, a.action(func() { a.submit(a.draft) }))
}

// submit sends text, keeping the composer in sync with keyboard submits.
func (a *App) submit(text string) {
	trimmed := strings.TrimSpace(text)
	if command := composerCommandName(trimmed); command != "" {
		a.runComposerCommand(command)
		return
	}
	if trimmed == "" && !hasDetachedAttachments(a.attachments) {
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
