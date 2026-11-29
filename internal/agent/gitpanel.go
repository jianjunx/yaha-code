package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// refreshGit reads the repository's status and recent history in the
// background. A refresh asked for while one is running is remembered and
// run after it, so a stage that lands mid-read still shows up.
func (a *App) refreshGit() {
	root := a.workdir()
	if root == "" {
		return
	}
	if a.gitBusy {
		a.gitPending = true
		return
	}
	a.gitBusy = true
	a.gitPending = false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		st := workspace.ReadStatus(ctx, root)
		var log []workspace.CommitEntry
		var branches []string
		if st.Repo {
			log, _ = workspace.Log(ctx, st.Root, 15)
			branches, _ = workspace.Branches(ctx, st.Root)
		}
		a.update(func() {
			a.gitBusy = false
			a.git = st
			a.gitLog = log
			a.branches = branches
			a.markChanges()
			if a.gitPending {
				a.refreshGit()
			}
		})
	}()
}

// markChanges indexes every changed path by its absolute name, so the tree
// and the panel can color it without searching the status each build.
func (a *App) markChanges() {
	a.gitMarks = map[string]workspace.Change{}
	if !a.git.Repo {
		return
	}
	add := func(ch workspace.Change, staged, untracked bool) {
		c := ch
		c.Staged = staged
		c.Untracked = untracked
		a.gitMarks[filepath.Join(a.git.Root, ch.Path)] = c
	}
	for _, ch := range a.git.Staged {
		if _, ok := a.gitMarks[filepath.Join(a.git.Root, ch.Path)]; !ok {
			add(ch, true, false)
		}
	}
	for _, ch := range a.git.Changed {
		add(ch, false, false)
	}
	for _, ch := range a.git.Untracked {
		add(ch, false, true)
	}
}

// gitBody is the source control panel: branch, changes, commit box and the
// recent history.
func (a *App) gitBody(c *ui.Context) {
	if a.git.Root == "" {
		ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 18).Gap(6).Children(func() {
			ui.Spinner(c).FontSize(12).TextColor(design.Faint)
			ui.Text(c, "正在读取仓库…").FontSize(11.5).TextColor(design.Muted)
		})
		return
	}
	if _, err := os.Stat(a.git.Root); err != nil {
		ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
			ui.Icon(c, kit.Alert).FontSize(20).TextColor(design.Faint)
			ui.Text(c, "这个工作目录不在了").FontSize(12.5).TextColor(design.Text).
				TextAlign(ui.Center)
			ui.Text(c, a.git.Root).FontSize(10.2).TextColor(design.Faint).
				TextAlign(ui.Center).MaxLines(2)
			kit.PrimaryButton(c, "选择文件夹", a.pickFolder)
		})
		return
	}
	if !a.git.Repo {
		ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
			ui.Icon(c, kit.GitBranch).FontSize(22).TextColor(design.Faint)
			ui.Text(c, "这里还不是 Git 仓库").FontSize(12.5).TextColor(design.Text).
				TextAlign(ui.Center)
			ui.Text(c, filepath.Base(a.git.Root)).FontSize(10.5).TextColor(design.Faint).
				TextAlign(ui.Center).SingleLine()
			kit.PrimaryButton(c, "初始化仓库", a.initRepo)
		})
		return
	}
	ui.Column(c).Grow(1).Children(func() {
		a.gitBranchRow(c)
		kit.Hairline(c)
		ui.Scroll(c).Grow(1).Padding(2, 2, 8, 4).Children(func() {
			if !a.git.Dirty() {
				ui.Column(c).Padding(14, 8).Gap(4).Children(func() {
					ui.Text(c, "没有未提交的改动").FontSize(11.5).TextColor(design.Muted)
					ui.Text(c, "Codex 改过的文件会出现在这里。").FontSize(10.5).TextColor(design.Faint)
				})
			} else {
				a.gitSection(c, "暂存的更改", a.git.Staged, true)
				a.gitSection(c, "更改", a.git.Changed, false)
				a.gitSection(c, "未跟踪", a.git.Untracked, false)
			}
			a.gitHistory(c)
		})
		kit.Hairline(c)
		a.commitBox(c)
	})
}

// gitBranchRow is the current branch, its divergence, and a menu to switch.
func (a *App) gitBranchRow(c *ui.Context) {
	row := ui.ButtonBase(c).Height(34).Padding(0, 9, 0, 11).Gap(7).
		Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	row.Children(func() {
		ui.Icon(c, kit.GitBranch).FontSize(13).TextColor(design.AccentInk)
		ui.Text(c, a.git.Branch).Font(design.Mono).FontSize(11.5).FontWeight(500).
			TextColor(design.Text).SingleLine().Ellipsis("…").Grow(1)
		if a.gitBusy {
			ui.Spinner(c).FontSize(10).TextColor(design.Faint)
		}
		if a.git.Ahead > 0 {
			kit.StatusTag(c, fmt.Sprintf("↑%d", a.git.Ahead), "blue")
		}
		if a.git.Behind > 0 {
			kit.StatusTag(c, fmt.Sprintf("↓%d", a.git.Behind), "orange")
		}
		if a.git.Dirty() {
			kit.StatusDot(c, design.Orange, false)
		}
		ui.Icon(c, kit.ChevronDown).FontSize(10).TextColor(design.Faint)
	})
	row.Label("切换分支")
	row.Tooltip("当前分支 · 点击切换")
	row.PopoverMenu(func(m *ui.Menu) {
		if len(a.branches) == 0 {
			m.Item("没有其他分支").Disabled(true)
		}
		for _, name := range a.branches {
			n := name
			if m.Item(n).Radio(n == a.git.Branch).Chosen() {
				a.checkout(n)
			}
		}
		if a.git.Upstream != "" {
			m.Separator()
			m.Item("上游 " + a.git.Upstream).Disabled(true)
		}
		m.Separator()
		if m.Item("刷新").Chosen() {
			a.refreshGit()
		}
		if m.Item("在 Finder 中显示").Chosen() {
			a.revealInFinder(a.git.Root)
		}
	})
}

func (a *App) checkout(branch string) {
	st := a.git
	if branch == "" || branch == st.Branch {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := workspace.Checkout(ctx, st.Root, branch); err != nil {
			a.update(func() { a.setNotice("切换失败：" + shortErr(err.Error())) })
			return
		}
		a.update(func() {
			a.setNotice("已切换到 " + branch)
			a.closeDiffTabs()
			a.refreshTree(a.workdir())
			a.refreshGit()
		})
	}()
}

// gitSection is one group of changes: staged, unstaged, or untracked.
func (a *App) gitSection(c *ui.Context, title string, items []workspace.Change, staged bool) {
	if len(items) == 0 {
		return
	}
	ui.Row(c).Height(30).Padding(4, 7).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(design.Muted).Grow(1)
		kit.Tag(c, fmt.Sprint(len(items)), design.Ink3, design.Inset)
		label := "全部暂存"
		if staged {
			label = "全部取消"
		}
		b := ui.ButtonBase(c).Height(22).PaddingX(7).Radius(design.RadiusChip).Cursor(ui.CursorPointer)
		hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
		b.Children(func() {
			ui.Text(c, label).FontSize(10.2).FontWeight(500).TextColor(design.Ink2)
		})
		b.Label(label)
		b.OnClick(func() {
			paths := make([]string, 0, len(items))
			for _, ch := range items {
				paths = append(paths, ch.Path)
			}
			a.stagePaths(paths, !staged)
		})
	})
	for _, ch := range items {
		item := ch
		a.gitRow(c, item, staged)
	}
}

// gitRow is one changed file: its letter, path, counts, and the actions the
// editor shows on hover.
func (a *App) gitRow(c *ui.Context, ch workspace.Change, staged bool) {
	row := ui.ButtonBase(c).Height(26).FillWidth().Radius(design.RadiusControl).
		Padding(0, 6, 0, 7).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	_, name := filepath.Split(ch.Path)
	row.Children(func() {
		ui.Text(c, ch.Letter()).Font(design.Mono).FontSize(10.5).
			FontWeight(600).TextColor(changeColor(ch)).Width(12)
		// The panel is narrow: the file's own name earns the room, and the
		// folder it is in is in the tooltip.
		ui.Text(c, name).Font(design.Mono).FontSize(11).TextColor(design.Text).
			SingleLine().Ellipsis("…").Grow(1)
		if row.Hovered() {
			tip := "暂存"
			ic := kit.Plus
			if staged {
				tip, ic = "取消暂存", kit.Minus
			}
			kit.IconButtonSized(c, ic, 18, 10, design.Ink3, tip, func() {
				a.guardClick()
				a.stage(ch, !staged)
			})
			if !staged && !ch.Untracked {
				kit.IconButtonSized(c, kit.ArrowLeft, 18, 10, design.Ink3, "丢弃改动", func() {
					a.guardClick()
					a.discard(ch)
				})
			}
			return
		}
		if ch.Adds > 0 {
			ui.Textf(c, "+%d", ch.Adds).Font(design.Mono).FontSize(10).TextColor(design.Green)
		}
		if ch.Dels > 0 {
			ui.Textf(c, "-%d", ch.Dels).Font(design.Mono).FontSize(10).TextColor(design.Red)
		}
	})
	row.Label(ch.Path)
	row.Tooltip(ch.Path)
	row.OnClick(func() {
		if a.clickGuarded() {
			return
		}
		a.openDiffTab(ch, staged)
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if staged {
			if m.Item("取消暂存").Chosen() {
				a.stage(ch, false)
			}
		} else if m.Item("暂存").Chosen() {
			a.stage(ch, true)
		}
		if m.Item("查看改动").Chosen() {
			a.openDiffTab(ch, staged)
		}
		if m.Item("打开文件").Chosen() {
			a.openFileTab(filepath.Join(a.git.Root, ch.Path), 0)
		}
		m.Separator()
		if m.Item("在 Finder 中显示").Chosen() {
			a.revealInFinder(filepath.Join(a.git.Root, ch.Path))
		}
		if m.Item("复制路径").Chosen() {
			a.copyToClipboard(ch.Path, "已复制路径")
		}
		if !staged && !ch.Untracked && m.Item("丢弃改动…").Chosen() {
			a.discard(ch)
		}
	})
}

// gitHistory is the recent commits, each opening its patch in a tab.
func (a *App) gitHistory(c *ui.Context) {
	if len(a.gitLog) == 0 {
		return
	}
	ui.Box(c).Height(8)
	head := ui.ButtonBase(c).Height(28).Padding(4, 7).Gap(6).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Radius(design.RadiusChip)
	hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
	head.Children(func() {
		chev := ui.Icon(c, kit.ChevronRight).FontSize(9.5).TextColor(design.Faint)
		if a.gitHistoryOpen {
			chev.Rotate(90)
		}
		ui.Text(c, "最近提交").FontSize(11).FontWeight(600).TextColor(design.Muted).Grow(1)
		kit.Tag(c, fmt.Sprint(len(a.gitLog)), design.Ink3, design.Inset)
	})
	head.OnClick(func() {
		a.gitHistoryOpen = !a.gitHistoryOpen
		a.saveState()
	})
	if !a.gitHistoryOpen {
		return
	}
	for _, entry := range a.gitLog {
		e := entry
		row := ui.ButtonBase(c).Height(27).FillWidth().Radius(design.RadiusChip).
			Padding(0, 7).Gap(6).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
		row.Children(func() {
			ui.Text(c, e.Short).Font(design.Mono).FontSize(9.8).TextColor(design.Faint).Width(48)
			ui.Text(c, e.Subject).FontSize(11).TextColor(design.Ink2).
				SingleLine().Ellipsis("…").Grow(1)
			ui.Text(c, relativeTime(e.When)).FontSize(9.5).TextColor(design.Faint).SingleLine()
		})
		row.Label(e.Subject)
		row.Tooltip(e.Subject + " · " + e.Author)
		row.OnClick(func() { a.openCommitTab(e) })
	}
}

func (a *App) stage(ch workspace.Change, stage bool) {
	a.stagePaths([]string{ch.Path}, stage)
}

// stagePaths moves several paths in or out of the index at once.
func (a *App) stagePaths(paths []string, stage bool) {
	st := a.git
	if !st.Repo || len(paths) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if err := workspace.StageMany(ctx, st, paths, stage); err != nil {
			a.update(func() { a.setNotice("暂存失败：" + shortErr(err.Error())) })
			return
		}
		a.update(a.refreshGit)
	}()
}

// discard throws away a file's uncommitted changes, after asking.
func (a *App) discard(ch workspace.Change) {
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "丢弃改动",
			Message:            "丢弃 " + ch.Path + " 的改动？",
			Detail:             "这一步无法撤销。已暂存的改动也会一起丢掉。",
			Buttons:            []string{"取消", "丢弃"},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		st := a.git
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := workspace.Discard(ctx, st, ch.Path); err != nil {
				a.update(func() { a.setNotice("丢弃失败：" + shortErr(err.Error())) })
				return
			}
			a.update(func() {
				a.setNotice("已丢弃 " + ch.Path)
				a.closeDiffTabs()
				a.refreshGit()
				a.reloadDir(filepath.Join(a.git.Root, filepath.Dir(ch.Path)))
			})
		}()
	}()
}

func (a *App) initRepo() {
	root := a.git.Root
	if root == "" {
		root = a.workdir()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if err := workspace.Init(ctx, root); err != nil {
			a.update(func() { a.setNotice("初始化失败：" + shortErr(err.Error())) })
			return
		}
		a.update(func() {
			a.setNotice("已初始化 Git 仓库")
			a.refreshGit()
		})
	}()
}

// commitBox is the message field and the button that records the index.
func (a *App) commitBox(c *ui.Context) {
	ui.Column(c).Padding(8, 9, 9, 9).Gap(7).Background(design.Inset).Children(func() {
		ta := ui.TextAreaBase(c, &a.commitDraft).Lines(2, 5).FontSize(12.5).
			TextColor(design.Text).Placeholder("提交信息（⌘↵ 提交）").
			PlaceholderColor(design.Ink3).Padding(8).Radius(design.RadiusControl).
			Background(design.Surface).Border(1, design.LineStrong).FillWidth()
		ta.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods&ui.Cmd != 0 {
				a.commitDraft = k.Text()
				a.commit()
				return true
			}
			return false
		})
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			if a.gitBusy {
				ui.Spinner(c).FontSize(10).TextColor(design.Faint)
			}
			ui.Textf(c, "%d 个已暂存", len(a.git.Staged)).Font(design.Mono).
				FontSize(9.8).TextColor(design.Faint)
			ui.Spacer(c).Grow(1)
			btn := kit.PrimaryButton(c, "提交", a.commit)
			btn.Disabled(!a.canCommit())
		})
	})
}

func (a *App) canCommit() bool {
	return a.git.Repo && len(a.git.Staged) > 0 && strings.TrimSpace(a.commitDraft) != "" && !a.gitBusy
}

func (a *App) commit() {
	if !a.canCommit() {
		return
	}
	st := a.git
	msg := strings.TrimSpace(a.commitDraft)
	a.gitBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := workspace.Commit(ctx, st, msg)
		a.update(func() {
			a.gitBusy = false
			if err != nil {
				a.setNotice("提交失败：" + firstLineOf(out))
				a.refreshGit()
				return
			}
			a.commitDraft = ""
			a.closeDiffTabs()
			a.setNotice(firstLineOf(out))
			a.refreshGit()
		})
	}()
}
