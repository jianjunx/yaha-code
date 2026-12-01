package agent

import (
	"context"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

var composerCommands = []struct{ name, title string }{
	{"/new", "新建对话"},
	{"/copy", "复制对话"},
	{"/hooks", "查看钩子信任设置"},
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
	if space := strings.LastIndexFunc(draft, unicode.IsSpace); space >= 0 {
		_, width := utf8.DecodeRuneInString(draft[space:])
		start = space + width
	}
	token := draft[start:]
	if strings.HasPrefix(token, "@") {
		return start, token[1:], true
	}
	return 0, "", false
}

func (a *App) searchMention() {
	_, query, ok := mentionToken(a.draft)
	root := a.workdir()
	a.mentionSeq++
	seq := a.mentionSeq
	a.mentionRoot, a.mentionQuery, a.mentionFiles = root, query, nil
	a.mentionBusy = false
	if ok {
		a.pickerOpen = true
	}
	cli := a.cli
	if !ok || query == "" || cli == nil {
		return
	}
	a.mentionBusy = true
	time.AfterFunc(160*time.Millisecond, func() {
		a.update(func() {
			if seq != a.mentionSeq {
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				var res struct {
					Files []struct {
						Path string
						Kind string `json:"match_type"`
					}
				}
				err := cli.Call(ctx, "fuzzyFileSearch", map[string]any{"query": query, "roots": []string{root}}, &res)
				a.update(func() {
					if seq != a.mentionSeq || a.workdir() != root {
						return
					}
					a.mentionBusy = false
					if err != nil {
						return
					}
					for _, file := range res.Files {
						if file.Kind == "file" {
							a.mentionFiles = append(a.mentionFiles, file.Path)
						}
						if len(a.mentionFiles) == 6 {
							break
						}
					}
				})
			}()
		})
	})
}

type composerOption struct {
	label, detail string
	icon          *ui.SVG
	choose        func()
}

func (a *App) composerOptions(draft string) []composerOption {
	commandText := strings.TrimSpace(draft)
	var options []composerOption
	if strings.HasPrefix(commandText, "/") && !strings.ContainsAny(commandText, " \t\n") {
		for _, command := range composerCommands {
			if strings.HasPrefix(command.name, commandText) {
				options = append(options, composerOption{
					label: command.name, detail: command.title, icon: kit.Terminal,
					choose: func() { a.runComposerCommand(command.name) },
				})
			}
		}
		return options
	}
	start, query, ok := mentionToken(draft)
	if !ok {
		return nil
	}
	root := a.workdir()
	if query != "" && query == a.mentionQuery && root == a.mentionRoot {
		for _, file := range a.mentionFiles {
			folder := filepath.Dir(file)
			if folder == "." {
				folder = ""
			}
			options = append(options, composerOption{
				label: filepath.Base(file), detail: folder, icon: kit.FileText,
				choose: func() {
					if !filepath.IsAbs(file) {
						file = filepath.Join(root, file)
					}
					a.addAttachment(file)
					a.draft = draft[:start]
				},
			})
		}
	}
	return append(options, composerOption{
		label: "选择文件…", icon: kit.Folder,
		choose: func() {
			before := len(a.attachments)
			a.pickFiles()
			if len(a.attachments) > before {
				a.draft = draft[:start]
			}
		},
	})
}

func (a *App) chooseComposerOption(option composerOption) {
	a.pickerOpen = false
	a.pickerIndex = 0
	a.mentionSeq++
	a.focusComposer = true
	option.choose()
}

func (a *App) composerPickerKey(k ui.TextKey) bool {
	if !a.pickerOpen || k.Mods != 0 {
		return false
	}
	options := a.composerOptions(k.Text())
	if len(options) == 0 {
		return false
	}
	switch k.Key {
	case ui.KeyEscape:
		a.pickerOpen = false
	case ui.KeyUp:
		a.pickerIndex = (a.pickerIndex + len(options) - 1) % len(options)
	case ui.KeyDown:
		a.pickerIndex = (a.pickerIndex + 1) % len(options)
	case ui.KeyEnter:
		if a.mentionBusy && len(options) == 1 {
			return true
		}
		a.chooseComposerOption(options[min(a.pickerIndex, len(options)-1)])
		k.SetText(a.draft)
	default:
		return false
	}
	return true
}

func (a *App) composerPicker(c *ui.Context, anchor ui.Element) {
	if !a.pickerOpen {
		return
	}
	options := a.composerOptions(a.draft)
	if len(options) == 0 {
		return
	}
	_, query, filePicker := mentionToken(a.draft)
	title := "指令"
	if filePicker {
		title = "引用文件"
	}
	panel := ui.PopoverBase(c, anchor, &a.pickerOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 16, 0).
			Width(360).MaxWidthPercent(94).Padding(5).Radius(design.RadiusCard).
			Background(design.Surface).Border(1, design.LineStrong)
		design.Shadow(panel, 3)
		ui.Column(c).FillWidth().Children(func() {
			ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(design.Muted).Padding(5, 8, 4, 8)
			if filePicker && query != "" && len(options) == 1 {
				status := "未找到匹配文件"
				if a.mentionBusy {
					status = "正在搜索…"
				}
				ui.Text(c, status).FontSize(12).TextColor(design.Muted).Padding(3, 8, 6, 8)
			}
			ui.Scroll(c).MaxHeight(236).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for i, option := range options {
						selected := i == a.pickerIndex
						row := ui.ButtonBase(c).Height(32).FillWidth().PaddingX(8).Gap(8).
							AlignItems(ui.Center).Justify(ui.Start).Radius(design.RadiusControl).KeepFocus().Cursor(ui.CursorPointer)
						rest := ui.Transparent
						if selected {
							rest = design.AccentTint
						}
						hoverSurface(row, rest, design.Hover, design.Hover2)
						row.Label(option.label).AccessSelected(selected).OnClick(func() { a.chooseComposerOption(option) })
						row.Children(func() {
							ui.Icon(c, option.icon).FontSize(13).TextColor(design.Ink3)
							title := ui.Text(c, option.label).FontSize(12.5).TextColor(design.Ink).
								SingleLine().Ellipsis("…").Shrink(1)
							if option.detail != "" {
								title.MaxWidthPercent(60)
							}
							if option.detail != "" {
								ui.Text(c, option.detail).FontSize(11.5).TextColor(design.Muted).
									SingleLine().Ellipsis("…").Shrink(1).Grow(1)
							}
						})
					}
				})
			})
		})
	})
	if panel.Dismissed() {
		a.pickerIndex = 0
	}
}

type hookReview struct {
	root  string
	busy  bool
	err   string
	hooks []hookEntry
}

type hookEntry struct {
	Key, CurrentHash, SourcePath, EventName, TrustStatus string
	HandlerType, Command, Server, Tool                   string
	IsManaged                                            bool
}

func (a *App) loadHookReview() {
	cli := a.cli
	if cli == nil {
		a.setNotice("Codex 尚未连接")
		return
	}
	review := &hookReview{root: a.workdir(), busy: true}
	a.hookReview = review
	go func() {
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
		a.update(func() {
			review.busy = false
			if err != nil {
				review.err = err.Error()
				return
			}
			for _, entry := range res.Data {
				review.hooks = append(review.hooks, entry.Hooks...)
				for _, problem := range entry.Errors {
					review.err += problem.Message + "\n"
				}
			}
		})
	}()
}

func (a *App) trustHook(review *hookReview, hook hookEntry) {
	cli := a.cli
	if cli == nil || review.busy || a.hookReview != review || a.workdir() != review.root {
		return
	}
	review.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hash, contentHash, _ := strings.Cut(hook.CurrentHash, "/")
		trust := map[string]string{"trusted_hash": hash}
		if contentHash != "" {
			trust["trusted_content_hash"] = contentHash
		}
		err := cli.Call(ctx, "config/batchWrite", map[string]any{
			"edits": []map[string]any{{
				"keyPath": "hooks.state", "mergeStrategy": "upsert",
				"value": map[string]any{hook.Key: trust},
			}},
			"reloadUserConfig": true,
		}, nil)
		a.update(func() {
			if a.hookReview != review {
				return
			}
			review.busy = false
			if err != nil {
				review.err = err.Error()
			} else if a.workdir() == review.root {
				a.loadHookReview()
			}
		})
	}()
}

func (a *App) hookReviewCard(c *ui.Context) {
	review := a.hookReview
	if review == nil || review.root != a.workdir() {
		return
	}
	ui.Column(c).Padding(10).Gap(7).Background(design.Inset).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "钩子信任").FontSize(12).FontWeight(600).Grow(1)
			kit.IconButtonSized(c, kit.X, 22, 11, design.Ink3, "关闭钩子设置", func() { a.hookReview = nil })
		})
		if review.busy {
			ui.Text(c, "正在读取钩子…").TextColor(design.Muted)
		}
		if review.err != "" {
			ui.Text(c, review.err).TextColor(design.Red).Selectable()
		}
		if !review.busy && review.err == "" && len(review.hooks) == 0 {
			ui.Text(c, "当前工作区没有可用钩子").TextColor(design.Muted)
		}
		ui.Scroll(c).MaxHeight(180).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				for _, h := range review.hooks {
					ui.Column(c).Key(h.Key).Gap(2).Children(func() {
						ui.Text(c, h.EventName+" · "+h.TrustStatus).FontSize(12).FontWeight(600)
						if h.SourcePath != "" {
							kit.QuietButton(c, h.SourcePath, func() { a.openFileTab(h.SourcePath, 0) })
						}
						if h.Command != "" {
							ui.Text(c, h.Command).Font(design.Mono).FontSize(11).Selectable()
						} else if h.Tool != "" {
							ui.Text(c, h.Server+" / "+h.Tool).FontSize(11).Selectable()
						}
						if !review.busy && !h.IsManaged && h.Key != "" && h.CurrentHash != "" &&
							(h.TrustStatus == "untrusted" || h.TrustStatus == "modified") {
							kit.QuietButton(c, "信任此版本", func() { a.trustHook(review, h) })
						}
					})
				}
			})
		})
	})
}
