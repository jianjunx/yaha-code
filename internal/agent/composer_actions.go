package agent

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-codex/internal/agentapi"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var composerCommands = []struct{ name, title string }{
	{"/new", "新建对话"},
	{"/copy", "复制对话"},
	{"/hooks", "查看钩子信任设置"},
}

func composerCommandName(text string) string {
	for _, command := range composerCommands {
		if text == command.name || text == commandChipText(command.name) {
			return command.name
		}
	}
	return ""
}

func (a *App) runComposerCommand(name string) {
	a.draft = ""
	switch name {
	case "/new":
		a.newThread()
	case "/copy":
		a.copyTranscript()
	case "/hooks":
		a.loadHookReview()
	}
}

func mentionToken(draft string) (start int, query string, ok bool) {
	return prefixedToken(draft, "@")
}

func prefixedToken(draft, prefix string) (start int, query string, ok bool) {
	if space := strings.LastIndexFunc(draft, unicode.IsSpace); space >= 0 {
		_, width := utf8.DecodeRuneInString(draft[space:])
		start = space + width
	}
	token := draft[start:]
	if i := strings.LastIndex(token, prefix); i > 0 {
		prev, _ := utf8.DecodeLastRuneInString(token[:i])
		if unicode.Is(unicode.Han, prev) || strings.ContainsRune("（([，。！？：、", prev) {
			start += i
			token = token[i:]
		}
	}
	if strings.HasPrefix(token, prefix) {
		return start, token[1:], true
	}
	return 0, "", false
}

type composerOption struct {
	label, detail string
	icon          *ui.SVG
	choose        func()
}

func (a *App) composerOptions(draft string) []composerOption {
	_, commandText, commandActive := prefixedToken(draft, "/")
	var options []composerOption
	if commandActive {
		for _, command := range composerCommands {
			if strings.HasPrefix(command.name, "/"+commandText) {
				options = append(options, composerOption{
					label: command.name, detail: command.title, icon: kit.Terminal,
					choose: func() {
						a.selectComposerToken("/")
						a.insertComposer(commandChipText(command.name))
					},
				})
			}
		}
		return options
	}
	if _, query, ok := prefixedToken(draft, "$"); ok {
		return a.dollarOptions(query)
	}
	_, query, ok := mentionToken(draft)
	if !ok {
		return nil
	}
	root := a.workdir()
	if query == a.mentionQuery && root == a.mentionRoot {
		for _, file := range a.mentionFiles {
			folder := filepath.Dir(file)
			if folder == "." {
				folder = ""
			}
			options = append(options, composerOption{
				label: filepath.Base(file), detail: folder, icon: kit.FileGlyph(file),
				choose: func() {
					if !filepath.IsAbs(file) {
						file = filepath.Join(root, file)
					}
					a.selectComposerToken("@")
					a.addAttachment(file)
				},
			})
		}
	}
	return append(options, composerOption{
		label: "选择文件…", icon: kit.Folder,
		choose: func() {
			a.pickFiles(true)
		},
	})
}

func (a *App) chooseComposerOption(option composerOption) {
	a.pickerOpen = false
	a.pickerIndex = 0
	a.focusComposer = true
	option.choose()
}

func (a *App) composerPickerKey(key ui.Key, mods ui.Modifiers) bool {
	if !a.pickerOpen || mods != 0 {
		return false
	}
	if key == ui.KeyEscape {
		a.pickerOpen = false
		return true
	}
	options := a.composerOptions(a.composerPrefix())
	if len(options) == 0 {
		_, _, dollar := prefixedToken(a.composerPrefix(), "$")
		return dollar && a.dollars.loading > 0 && (key == ui.KeyTab || key == ui.KeyEnter)
	}
	switch key {
	case ui.KeyUp:
		a.pickerReveal = true
		a.pickerIndex = (a.pickerIndex + len(options) - 1) % len(options)
	case ui.KeyDown:
		a.pickerReveal = true
		a.pickerIndex = (a.pickerIndex + 1) % len(options)
	case ui.KeyEnter, ui.KeyTab:
		if a.mentionBusy && len(options) == 1 {
			return true
		}
		a.chooseComposerOption(options[min(a.pickerIndex, len(options)-1)])
	default:
		return false
	}
	return true
}

func (a *App) composerPicker(anchor ui.Element) {
	if !a.pickerOpen {
		return
	}
	prefix := a.composerPrefix()
	options := a.composerOptions(prefix)
	_, _, dollar := prefixedToken(prefix, "$")
	if len(options) == 0 && !dollar {
		return
	}
	_, _, filePicker := mentionToken(prefix)
	title := "指令"
	if dollar {
		title = "技能、插件和应用"
	}
	if filePicker {
		title = "引用文件"
	}

	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			a.pickerIndex = 0
			a.pickerOpen = false
		}
	})
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(s.Width(360), s.MaxWidth(s.Percent(94)), s.Padding(5))
		design.Popover(panel)
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Text(title).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(design.Muted), s.Padding(5, 8, 4, 8))

			if dollar && len(options) == 0 {
				ui.Text(a.dollars.status()).Style(s.FontSize(12), s.TextColor(design.Muted), s.Padding(3, 8, 6, 8))
			}

			if filePicker && len(options) == 1 {
				status := "未找到匹配文件"
				if a.mentionBusy {
					status = "正在索引项目文件…"
				}
				if !a.mentionBusy && a.mentionIndex.err != nil {
					status = "文件索引未完整加载，请刷新项目后重试"
				}
				ui.Text(status).Style(s.FontSize(12), s.TextColor(design.Muted), s.Padding(3, 8, 6, 8))
			}
			indices := make([]int, len(options))
			for i := range indices {
				indices[i] = i
			}
			list := ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				option := options[i]
				selected := i == a.pickerIndex
				row := ui.ButtonBase().Style(s.Height(32), s.Width(s.Fill), s.Padding(0, 8, 0, 8), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer)).KeepFocus()
				rest := s.Transparent
				if selected {
					rest = design.AccentTint
				}
				hoverSurface(row, rest, design.Hover, design.Hover2)
				row.Label(option.label).AccessSelected(selected).OnClick(a.action(func() { a.chooseComposerOption(option) }))
				row.Children(func() {
					if filePicker && option.icon != kit.Folder {
						ui.Image(option.icon).Style(s.Width(14), s.Height(14))
					} else {
						ui.Icon(option.icon).Style(s.FontSize(13), s.TextColor(design.Ink3))
					}
					title := ui.Text(option.label).Style(s.FontSize(12.5), s.TextColor(design.Ink), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))

					if option.detail != "" {
						title.Style(s.MaxWidth(s.Percent(60)))
						ui.Text(option.detail).Style(s.FontSize(11.5), s.TextColor(design.Muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.Grow(1))
					}
				})
			}).Style(s.Height(min(float32(len(options)*34), 236)), s.Width(s.Fill), s.Gap(2)).KeepFocus()
			if a.pickerReveal {
				a.pickerList = nil
			}
			list.TrackScroll(scrollState(&a.pickerList))
			if a.pickerReveal && len(options) > 0 {
				list.Reveal(min(a.pickerIndex, len(options)-1), 0, 32)
				a.pickerReveal = false
			}
			if dollar && len(options) > 0 && (a.dollars.loading > 0 || a.dollars.failed) {
				ui.Text(a.dollars.status()).Style(s.FontSize(11), s.TextColor(design.Muted), s.Padding(3, 8, 4, 8))
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 16})
}

type hookReview struct {
	root     string
	settings bool
	busy     bool
	err      string
	hooks    []hookEntry
	local    bool
}

func (review *hookReview) needsRefresh(root string) bool {
	return review == nil || review.root != root
}

type hookEntry struct {
	Key, CurrentHash, SourcePath, EventName, TrustStatus        string
	HandlerType, Command, Server, Tool, PluginID, StatusMessage string
	IsManaged, Enabled                                          bool
	Source                                                      string
}

func (a *App) loadHookReview() {
	a.hookPanelOpen = true
	a.loadHooks(false)
}

func (a *App) loadHooks(settings bool) {
	cli := a.codexClient()
	notConnected := "Codex 尚未连接"
	if settings {
		cli = a.settingsCodexClient()
	} else if a.agent != agentapi.KindCodex {
		cli = nil
		notConnected = "Hooks 面板只支持 Codex"
		if a.agent == agentapi.KindClaude {
			notConnected += "；Claude Code 的 hooks 请在 ~/.claude/settings.json 里配置"
		}
	} else if a.conn != ConnReady {
		cli = nil
	}

	review := &hookReview{root: a.workdir(), busy: true, settings: settings}
	if previous := a.hookReview; previous != nil && previous.root == review.root {
		review.hooks, review.local = previous.hooks, previous.local
	}
	a.hookReview = review
	publish := func(fn func()) {
		a.post(func() {
			if a.hookReview != review {
				return
			}
			fn()
			if settings && a.settingsOpen {
				a.refresh()
			} else {
				a.live.hooks.refresh()
			}
		})
	}
	go func() {
		local, localErr := projectHookPresence(review.root)
		publish(func() {
			review.local = local || localErr != nil
		})
		if cli == nil {
			publish(func() {
				review.busy, review.err = false, notConnected
				if localErr != nil {
					review.err = settingsError(localErr)
				}
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var res struct {
			Data []struct {
				Hooks    []hookEntry
				Warnings []string
				Errors   []struct{ Message string }
			}
		}
		err := cli.Call(ctx, "hooks/list", map[string]any{"cwds": []string{review.root}}, &res)
		var plugins extensionSettings
		if err == nil && settings {
			err = plugins.read(ctx, cli, review.root, 0, false)
		}
		publish(func() {
			review.busy = false
			if localErr != nil {
				review.err = settingsError(localErr) + "\n"
			}
			if err != nil {
				review.err += settingsError(err)
				return
			}
			review.hooks = nil
			for _, entry := range res.Data {
				for _, hook := range entry.Hooks {
					if (!settings && !hook.inProject(review.root)) || hook.IsManaged || (hook.Source != "user" && hook.Source != "project" && hook.Source != "plugin") {
						continue
					}
					if hook.Source == "plugin" && !slices.ContainsFunc(plugins.plugins, func(p settingsPlugin) bool { return p.ID == hook.PluginID && p.Installed }) {
						continue
					}
					review.hooks = append(review.hooks, hook)
				}
				for _, problem := range entry.Errors {
					review.err += problem.Message + "\n"
				}
			}
		})
	}()
}

func (hook hookEntry) active() bool {
	return hook.Enabled && (hook.TrustStatus == "trusted" || hook.TrustStatus == "managed")
}

func (hook hookEntry) enabledState(enabled bool) (map[string]any, error) {
	state := map[string]any{"enabled": enabled}
	if enabled {
		hash, contentHash, _ := strings.Cut(hook.CurrentHash, "/")
		if hash == "" {
			return nil, errors.New("无法读取钩子版本，请刷新后重试")
		}
		state["trusted_hash"] = hash
		if contentHash != "" {
			state["trusted_content_hash"] = contentHash
		}
	}
	return state, nil
}

func (a *App) setHookEnabled(review *hookReview, hook hookEntry, enabled bool) {
	state, err := hook.enabledState(enabled)
	if err != nil {
		review.err = err.Error()
		return
	}
	a.writeHookState(review, hook, state)
}

func (a *App) writeHookState(review *hookReview, hook hookEntry, value map[string]any) {
	cli := a.codexClient()
	if review.settings {
		cli = a.settingsCodexClient()
	}
	if cli == nil || review.busy || a.hookReview != review || a.workdir() != review.root || hook.IsManaged || hook.Key == "" {
		return
	}
	review.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := writeSettings(ctx, cli, "hooks.state", map[string]any{hook.Key: value}, "upsert", "", "")
		a.update(func() {
			if a.hookReview != review {
				return
			}
			review.busy = false
			if err != nil {
				review.err = err.Error()
			} else if a.workdir() == review.root {
				a.loadHooks(review.settings)
			}
		})
	}()
}

func (a *App) hookSwitch(review *hookReview, hook hookEntry) {
	a.extensionSwitch(hookEventLabel(hook.EventName)+" 启用", hook.active(), review.busy || hook.IsManaged || hook.Key == "", func(enabled bool) {
		a.setHookEnabled(review, hook, enabled)
	}).Style(s.Width(30), s.Height(18)).Tooltip("开启时信任并执行当前版本")
}

func (hook hookEntry) inProject(root string) bool {
	if root == "" || hook.Source != "project" || hook.IsManaged {
		return false
	}
	relative, err := filepath.Rel(filepath.Join(root, ".codex"), hook.SourcePath)
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}

func (a *App) hookChip() {
	if a.agent != agentapi.KindCodex {
		a.hookPanelOpen = false
		return
	}
	root := a.workdir()
	review := a.hookReview
	if a.win != nil && !a.settingsOpen {
		if review.needsRefresh(root) {
			if review == nil || review.root != root {
				a.hookPanelOpen = false
			}
			a.loadHooks(false)
			review = a.hookReview
		}
	}
	if review == nil || review.root != root {
		a.hookPanelOpen = false
		return
	}
	found := slices.ContainsFunc(review.hooks, func(h hookEntry) bool { return h.inProject(root) })
	if !found && !review.local {
		a.hookPanelOpen = false
		return
	}

	button := ui.ButtonBase().Key("project-hooks").Style(s.Height(24), s.Width(28), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).Label("项目钩子").Tooltip("项目钩子")
	hoverSurface(button, s.Transparent, design.Hover, design.Hover2)
	button.Children(func() { ui.Icon(kit.Hook).Style(s.FontSize(14), s.TextColor(design.Ink2)) })
	open := ui.NewSignal(a.hookPanelOpen)
	ui.Watch(open.Get, func(v, _ bool) {
		if v && !a.hookPanelOpen && !review.busy && a.win != nil {
			a.loadHooks(false)
		}
		a.hookPanelOpen = v
	})
	button.PopoverMenuButton(func(menu *ui.Menu) {
		if review.busy {
			menu.Item("正在读取项目钩子状态…").Disabled(true)
		}
		if !found && !review.busy {
			menu.Item("检测到本地钩子，Codex 暂未返回可管理状态").Disabled(true)
		}
		if review.err != "" {
			menu.Item(review.err).Disabled(true)
		}

		for _, hook := range review.hooks {
			if !hook.inProject(root) {
				continue
			}
			label := hookEventLabel(hook.EventName)
			item := menu.Item(label).ID(hook.Key).Tooltip(hook.StatusMessage).Content(func(content ui.MenuItemContent) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(s.FontSize(12.5), s.Grow(1), s.SingleLine(true))

					a.hookSwitch(review, hook)
				})
			})
			item.Disabled(review.busy).OnClick(a.action(func() { a.setHookEnabled(review, hook, !hook.active()) }))
		}
		menu.Separator()
		menu.Item("刷新钩子").Disabled(review.busy).OnClick(a.action(func() {
			a.loadHooks(false)
		}))
	}, ui.PopoverMenuButtonOptions{
		Open: open, Panel: s.Width(224), Item: s.Of(s.Height(34), s.Padding(3, 8)),
	})
}
