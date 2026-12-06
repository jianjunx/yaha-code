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
func (a *App) refreshGit() { a.readGit(true) }

func (a *App) readGit(full bool) {
	root := a.workdir()
	if root == "" {
		return
	}
	full = full || a.gitWorkdir != root
	if a.gitBusy {
		a.gitPending = true
		a.gitPendingFull = a.gitPendingFull || full
		return
	}
	a.gitBusy = true
	a.gitPending = false
	a.gitPendingFull = false
	epoch := a.gitEpoch
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		st := workspace.ReadStatus(ctx, root)
		var log []workspace.CommitEntry
		var branches []string
		var remotes []string
		if st.Repo && full {
			log, _ = workspace.Log(ctx, st.Root, 15)
			branches, _ = workspace.Branches(ctx, st.Root)
			remotes, _ = workspace.RemoteBranches(ctx, st.Root)
		}
		a.update(func() {
			if epoch != a.gitEpoch {
				return
			}
			a.gitBusy = false
			if root != a.workdir() {
				if a.gitPending {
					a.refreshGit()
				}
				return
			}
			a.gitWorkdir = root
			a.git = st
			if full {
				a.gitLog = log
				a.branches = branches
				a.remotes = remotes
			}
			a.markChanges()
			if a.gitPending {
				a.readGit(a.gitPendingFull)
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

// gitBody is the source control panel, laid out as an editor's is: the
// branch, the message with the button that commits it, then the changes
// and the recent history.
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
	ui.Column(c).Height(0).Grow(1).Children(func() {
		a.gitBranchRow(c)
		kit.Hairline(c)
		a.commitBox(c)
		kit.Hairline(c)
		if !a.git.Dirty() {
			ui.Column(c).Padding(14, 8).Gap(4).Children(func() {
				ui.Text(c, "没有未提交的改动").FontSize(11.5).TextColor(design.Muted)
			})
			ui.Box(c).Grow(1)
		} else {
			a.gitChangeList(c)
		}
		if len(a.gitLog) > 0 {
			kit.Hairline(c)
			a.gitHistory(c)
		}
	})
}

// gitBranchRow shows the current branch, its divergence, and the applicable remote actions.
func (a *App) gitBranchRow(c *ui.Context) {
	st := a.git
	row := ui.Row(c).Height(29).Padding(0, 7, 0, 5).Gap(2).AlignItems(ui.Center)
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	row.Children(func() {
		pick := ui.ButtonBase(c).Grow(1).Height(24).Gap(5).Justify(ui.Start).
			Radius(design.RadiusChip).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		pick.Children(func() {
			ui.Icon(c, kit.GitBranch).FontSize(14).TextColor(design.AccentInk).Shrink(0)
			ui.Text(c, st.Branch).Font(design.Mono).FontSize(11.5).FontWeight(500).
				TextColor(design.Text).SingleLine().Ellipsis("…").Shrink(1)
			if st.Ahead > 0 {
				gitBranchCount(c, kit.ArrowUp, design.RedInk, st.Ahead, "未推送")
			}
			if st.Behind > 0 {
				gitBranchCount(c, kit.ArrowDown, design.GreenInk, st.Behind, "可拉取")
			}
		})
		tip := "当前分支 · 点击选择本地或远程分支"
		if st.Upstream != "" {
			tip += " · 上游 " + st.Upstream
		}
		pick.Label("切换分支").Bind(&a.branchAnchor).Tooltip(tip)
		pick.OnClick(func() {
			if a.gitQuick != nil && a.gitQuick.verb == "checkout" {
				a.closeGitQuick()
				return
			}
			a.openGitQuick("checkout")
		})

		if a.gitBusy || a.gitRemoteBusy {
			ui.Spinner(c).FontSize(10).TextColor(design.Faint).Shrink(0)
		}
		busy := a.gitBusy || a.gitRemoteBusy || a.gitCheckoutBusy
		if st.Ahead > 0 {
			gitBranchAction(c, kit.Upload, "推送", busy, func() {
				a.gitRemote("推送", workspace.Push)
			})
		}
		if st.Behind > 0 {
			gitBranchAction(c, kit.Download, "拉取", busy, a.gitPull)
		}
		if st.Ahead > 0 && st.Behind > 0 {
			gitBranchAction(c, kit.Refresh, "同步", busy, func() {
				a.gitRemote("同步", workspace.Sync)
			})
		}
	})
}

func gitBranchAction(c *ui.Context, icon *ui.SVG, label string, disabled bool, click func()) {
	c.Key("git-branch-action:" + label)
	b := kit.IconButtonSized(c, icon, 23, 14, design.Ink2, label, click).
		Label(label).Disabled(disabled).Shrink(0)
	if !disabled && (b.Hovered() || b.Focused()) {
		b.Border(1, design.LineStrong)
	}
}

func gitBranchCount(c *ui.Context, icon *ui.SVG, color ui.Color, count int, label string) {
	ui.Row(c).Gap(1).AlignItems(ui.Center).Shrink(0).Label(fmt.Sprintf("%d 个%s的提交", count, label)).Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(color)
		ui.Text(c, fmt.Sprint(count)).Font(design.Mono).FontSize(11).TextColor(color).SingleLine()
	})
}

// checkout takes the tree to a branch. A remote-tracking name comes down
// as a local branch that tracks it: leaving for someone else's work means
// wanting that work, not a detached HEAD.
func (a *App) checkout(ref string) {
	root := a.workdir()
	jobs := a.gitJobsFor(root)
	st := a.git
	if a.gitCheckoutBusy || ref == "" || ref == st.Branch {
		return
	}
	remote := a.isRemoteRef(ref)
	a.gitCheckoutBusy = true
	jobs.checkout = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var err error
		done := "已切换到 " + ref
		if remote {
			err = workspace.CheckoutRemote(ctx, st.Root, ref)
			done = "已切到 " + localBranchName(ref) + "（跟踪 " + ref + "）"
		} else {
			err = workspace.Checkout(ctx, st.Root, ref)
		}
		a.update(func() {
			jobs.checkout = false
			if root != a.workdir() {
				return
			}
			a.gitCheckoutBusy = false
			if err != nil {
				a.setNotice("切换失败：" + shortErr(err.Error()))
				return
			}
			a.setNotice(done)
			a.closeDiffTabs()
			a.refreshTree(a.workdir())
			a.refreshGit()
		})
	}()
}

// isRemoteRef reports whether a name the panel holds is one of the
// remote's branches rather than a local one with a slash in it.
func (a *App) isRemoteRef(name string) bool {
	for _, remote := range a.remotes {
		if remote == name {
			return true
		}
	}
	return false
}

// localBranchName is what Git will call the local branch a remote ref
// becomes: everything after the remote's own name.
func localBranchName(ref string) string {
	if i := strings.Index(ref, "/"); i >= 0 {
		return ref[i+1:]
	}
	return ref
}

// gitGroup is which kind of rows a section holds: the actions its header
// offers, and whether its rows are in the index, follow from it.
type gitGroup int

const (
	gitStaged gitGroup = iota
	gitChanged
	gitUntracked
)

// gitSection is one group of changes: staged, unstaged, or untracked. Its
// header folds it away, and carries the bulk actions Git offers on that
// group, as an editor's header does.
// gitEntry is one line of the changes list: a section's head, then its files.
type gitEntry struct {
	group gitGroup
	count int // a head's files
	ch    workspace.Change
	head  bool
}

// gitEntries lays the three sections out as list rows, a folded one leaving
// its files out. The rows are reused every frame, and the list builds only
// those on screen: a refactor touching a hundred files stays one frame's
// work of a handful of rows.
func (a *App) gitEntries() []gitEntry {
	rows := a.gitRows[:0]
	for _, section := range []struct {
		group gitGroup
		items []workspace.Change
	}{
		{gitStaged, a.git.Staged},
		{gitChanged, a.git.Changed},
		{gitUntracked, a.git.Untracked},
	} {
		if len(section.items) == 0 {
			continue
		}
		rows = append(rows, gitEntry{group: section.group, count: len(section.items), head: true})
		if a.gitFolded[section.group] {
			continue
		}
		for _, ch := range section.items {
			rows = append(rows, gitEntry{group: section.group, ch: ch})
		}
	}
	a.gitRows = rows
	return rows
}

// gitChangeList draws the changes in a virtual list, under the commit box.
func (a *App) gitChangeList(c *ui.Context) {
	rows := a.gitEntries()
	a.gitList.Key = func(i int) any {
		if rows[i].head {
			return "section:" + string(rune('0'+rows[i].group)) + string(rune(rows[i].group))
		}
		return "change:" + string(rune('0'+rows[i].group)) + ":" + rows[i].ch.Path
	}
	ui.List(c, &a.gitList, len(rows), func(i int) {
		ui.Column(c).FillWidth().Children(func() {
			row := rows[i]
			if row.head {
				a.gitSectionHead(c, row.group, row.count)
				return
			}
			a.gitRow(c, row.ch, row.group)
		})
	}).Height(0).Grow(1).FillWidth().ScrollbarStyle(design.PaneScrollbar).Padding(2, 2, 8, 4)
}

// gitGroupItems are the files of a section, as the panel has them.
func (a *App) gitGroupItems(group gitGroup) []workspace.Change {
	switch group {
	case gitStaged:
		return a.git.Staged
	case gitChanged:
		return a.git.Changed
	}
	return a.git.Untracked
}

// gitSectionTitle is a section's name.
func gitSectionTitle(group gitGroup) string {
	switch group {
	case gitStaged:
		return "暂存的更改"
	case gitChanged:
		return "更改"
	}
	return "未跟踪"
}

// gitSectionHead is one section's row: the fold, its name, its bulk actions
// and how many files it holds.
func (a *App) gitSectionHead(c *ui.Context, group gitGroup, count int) {
	items := a.gitGroupItems(group)
	title := gitSectionTitle(group)
	folded := a.gitFolded[group]
	head := ui.ButtonBase(c).Height(28).Padding(0, 5).Gap(4).FillWidth().
		Radius(design.RadiusChip).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
	head.Children(func() {
		chev := ui.Icon(c, kit.ChevronRight).FontSize(panelChevronSize).TextColor(design.Faint)
		if !folded {
			chev.Rotate(90)
		}
		ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(design.Muted).
			SingleLine().Grow(1)
		a.gitSectionActions(c, items, group)
		kit.Tag(c, fmt.Sprint(len(items)), design.Ink3, design.Inset)
	})
	head.Label(title)
	head.Tooltip(title)
	head.OnClick(func() {
		// A bulk button beside the name took the click, not the fold.
		if a.clickGuarded() {
			return
		}
		if a.gitFolded == nil {
			a.gitFolded = map[gitGroup]bool{}
		}
		a.gitFolded[group] = !folded
	})
}

// gitSectionActions is the row of buttons beside a section's name: what the
// group's rows all offer at once.
func (a *App) gitSectionActions(c *ui.Context, items []workspace.Change, group gitGroup) {
	paths := make([]string, 0, len(items))
	for _, ch := range items {
		paths = append(paths, ch.Path)
	}
	if group == gitStaged {
		a.gitBulk(c, kit.Minus, "全部取消暂存", func() {
			a.stagePaths(paths, false)
		})
		return
	}
	a.gitBulk(c, kit.Check, "全部暂存", func() {
		a.stagePaths(paths, true)
	})
	a.gitBulk(c, kit.Undo, "全部丢弃…", func() {
		a.discardPaths(paths)
	})
}

// gitBulk is one bulk action on a section's header: quiet until the header
// is under the pointer, so the list stays calm.
func (a *App) gitBulk(c *ui.Context, ic *ui.SVG, tip string, onClick func()) {
	b := ui.ButtonBase(c).Size(22, 22).Radius(design.RadiusChip).
		Cursor(ui.CursorPointer).KeepFocus()
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		color := design.Ink3
		if b.Hovered() {
			color = design.Ink
		}
		ui.Icon(c, ic).FontSize(panelActionIconSize).TextColor(color)
	})
	b.Label(tip)
	b.Tooltip(tip)
	b.OnClick(func() {
		a.guardClick()
		onClick()
	})
}

// gitRow is one changed file, as an editor lists it: its icon, its name,
// the folder it sits in, and its status letter at the right.
func (a *App) gitRow(c *ui.Context, ch workspace.Change, group gitGroup) {
	staged := group == gitStaged
	row := ui.ButtonBase(c).Height(24).FillWidth().Radius(design.RadiusControl).
		Padding(0, 5, 0, 6).Gap(5).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	hoverSurface(row, ui.Transparent, design.Hover, design.Hover2)
	dir, name := filepath.Split(ch.Path)
	// The name keeps most of the row, but a long one ellipsizes instead of
	// pushing the folder and the letter out of it.
	nameW := a.panelWidth(c) * .58
	row.Children(func() {
		ui.Image(c, kit.FileGlyph(name)).Size(panelFileIconSize, panelFileIconSize).Shrink(0)
		ui.Text(c, name).Font(design.Mono).FontSize(11).TextColor(design.Text).
			SingleLine().Ellipsis("…").MaxWidth(nameW)
		if dir != "" {
			ui.Text(c, strings.TrimSuffix(dir, "/")).Font(design.Mono).FontSize(9.8).
				TextColor(design.Faint).SingleLine().Ellipsis("…").Grow(1)
		} else {
			ui.Spacer(c).Grow(1)
		}
		if row.Hovered() {
			tip := "暂存"
			ic := kit.Plus
			if staged {
				tip, ic = "取消暂存", kit.Minus
			}
			kit.IconButtonSized(c, ic, 22, panelActionIconSize, design.Ink3, tip, func() {
				a.guardClick()
				a.stage(ch, !staged)
			})
			if !staged {
				kit.IconButtonSized(c, kit.Undo, 22, panelActionIconSize, design.Ink3, "丢弃改动", func() {
					a.guardClick()
					a.discard(ch)
				}).Label("丢弃改动")
			}
			return
		}
		ui.Text(c, ch.Letter()).Font(design.Mono).FontSize(10.5).
			FontWeight(600).TextColor(changeColor(ch))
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
		if m.Item(revealFileLabel()).Chosen() {
			a.revealFile(filepath.Join(a.git.Root, ch.Path))
		}
		if m.Item("复制路径").Chosen() {
			a.copyToClipboard(ch.Path, "已复制路径")
		}
		if !staged && m.Item("丢弃改动…").Chosen() {
			a.discard(ch)
		}
	})
}

// gitHistory is the recent commits, each opening its patch in a tab.
func (a *App) gitHistory(c *ui.Context) {
	if len(a.gitLog) == 0 {
		return
	}
	ui.Column(c).Key("git-history").Label("最近提交区域").FillWidth().MaxHeight(300).Clip().Children(func() {
		head := ui.ButtonBase(c).Height(28).MinHeight(28).Shrink(0).FillWidth().Label("最近提交").Padding(4, 7).Gap(6).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Radius(design.RadiusChip)
		hoverSurface(head, ui.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			chev := ui.Icon(c, kit.ChevronRight).FontSize(panelChevronSize).TextColor(design.Faint)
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
		ui.Scroll(c).TrackScroll(&a.gitHistoryScroll).FillWidth().MaxHeight(272).Shrink(1).ScrollbarStyle(design.PaneScrollbar).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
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
			})
		})
	})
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
	a.discardPaths([]string{ch.Path})
}

// discardPaths throws away the changes of a whole section, asking once for
// all of them the way it does for a single row.
func (a *App) discardPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	st := a.git
	untracked := make(map[string]bool)
	for _, change := range st.Untracked {
		untracked[change.Path] = true
	}
	count := 0
	for _, path := range paths {
		if untracked[path] {
			count++
		}
	}
	go func() {
		message := "丢弃 " + paths[0] + " 的改动？"
		detail := "这一步无法撤销。已暂存的改动也会一起丢掉。"
		if len(paths) > 1 {
			message = fmt.Sprintf("丢弃这 %d 个文件的改动？", len(paths))
			detail = "所有这些文件的改动都会丢掉，已暂存的也一起，无法撤销。"
		}
		if count == len(paths) {
			detail = "未跟踪文件将移到废纸篓，可以从废纸篓恢复。"
		} else if count > 0 {
			detail = "已跟踪文件的改动（包括暂存内容）将恢复且无法撤销。未跟踪文件将移到废纸篓，可以从废纸篓恢复。"
		}
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "丢弃改动",
			Message:            message,
			Detail:             detail,
			Buttons:            []string{"取消", "丢弃"},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			err := workspace.DiscardMany(ctx, st, paths)
			a.update(func() {
				if err != nil {
					a.setNotice("丢弃失败：" + shortErr(err.Error()))
				} else {
					a.setNotice("已丢弃改动")
				}
				a.closeDiffTabs()
				a.refreshGit()
				a.refreshTree(a.workdir())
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

// commitBox is the message and the button that records the index, where an
// editor puts them: right above the changes they commit. The message is
// one line, as an editor's is: a commit's subject never needs more, and a
// box that grows would push the files it is about off the panel.
func (a *App) commitBox(c *ui.Context) {
	ui.Column(c).Padding(9, 9).Gap(6).Children(func() {
		placeholder := "提交信息（↵ 提交）"
		if a.git.Branch != "" {
			placeholder = fmt.Sprintf("提交信息（↵ 在 “%s” 提交）", a.git.Branch)
		}
		f := ui.TextInputBase(c, &a.commitDraft).FontSize(12).Height(30).PaddingX(8).
			Radius(design.RadiusControl).Background(design.Surface).
			Border(1, design.LineStrong).TextColor(design.Text).
			PlaceholderColor(design.Ink3).Placeholder(placeholder).FillWidth()
		f.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyEnter:
				a.commitDraft = k.Text()
				a.commit()
				return true
			case ui.KeyEscape:
				k.SetText("")
				a.commitDraft = ""
				return true
			}
			return false
		})
		a.commitButton(c)
	})
}

// commitButton is the full-width button under the message, carrying the
// number of files the commit will record.
func (a *App) commitButton(c *ui.Context) {
	can := a.canCommit()
	b := ui.ButtonBase(c).Height(30).FillWidth().Radius(design.RadiusControl).
		Cursor(ui.CursorPointer)
	bg := design.Accent
	switch {
	case !can:
		bg = design.Field
	case b.Pressed():
		bg = design.AccentPressed
		b.Scale(.99, .99)
	case b.Hovered():
		bg = design.AccentHover
	}
	b.Background(bg)
	b.Transition(ui.ElementTransition{Colors: true, Duration: design.Base * time.Millisecond})
	b.Children(func() {
		fg := design.OnAccent
		if !can {
			fg = design.Faint
		}
		ui.Icon(c, kit.Check).FontSize(panelActionIconSize).TextColor(fg)
		label := "提交"
		if n := len(a.git.Staged); n > 0 {
			label = fmt.Sprintf("提交（%d）", n)
		}
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg)
	})
	b.Label("提交")
	if a.gitBusy {
		b.Label("正在提交")
	}
	b.OnClick(a.commit)
	b.Disabled(!can)
}

// canCommit reports whether the box has what a commit needs: somewhere
// to put the message, and something to record — staged, or stageable once
// the box has asked.
func (a *App) canCommit() bool {
	return a.git.Repo && a.git.Dirty() && strings.TrimSpace(a.commitDraft) != "" && !a.gitBusy
}

func (a *App) commit() {
	if !a.canCommit() {
		return
	}
	root := a.workdir()
	jobs := a.gitJobsFor(root)
	jobs.commit = true
	st := a.git
	msg := strings.TrimSpace(a.commitDraft)
	a.gitBusy = true
	go func() {
		// Nothing in the index: an editor asks whether the changes it can
		// see should be staged and committed together, rather than
		// refusing the button the user just pressed.
		if len(st.Staged) == 0 {
			if !a.askStageAll(st) {
				a.update(func() {
					jobs.commit = false
					if root != a.workdir() {
						return
					}
					a.gitBusy = false
					a.refreshGit()
				})
				return
			}
			stageCtx, stageCancel := context.WithTimeout(context.Background(), 60*time.Second)
			err := workspace.StageAll(stageCtx, st)
			stageCancel()
			if err != nil {
				a.update(func() {
					jobs.commit = false
					if root != a.workdir() {
						return
					}
					a.gitBusy = false
					a.setNotice("暂存失败：" + shortErr(err.Error()))
					a.refreshGit()
				})
				return
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := workspace.Commit(ctx, st, msg)
		a.update(func() {
			jobs.commit = false
			if err == nil {
				a.finishProjectCommit(root, msg)
			}
			if root != a.workdir() {
				return
			}
			a.gitBusy = false
			if err != nil {
				a.setNotice("提交失败：" + firstLineOf(out))
				a.refreshGit()
				return
			}
			a.closeDiffTabs()
			a.setNotice(firstLineOf(out))
			a.refreshGit()
		})
	}()
}

// askStageAll is the question the commit box asks when the index is empty
// but the working tree is not, with the count of what it would record.
func (a *App) askStageAll(st workspace.Status) bool {
	n := len(st.Changed) + len(st.Untracked)
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:          mygo.MessageInfo,
		Title:         "没有已暂存的改动",
		Message:       "要把这些改动全部暂存并提交吗？",
		Detail:        fmt.Sprintf("%d 个文件会被暂存，然后一起提交。", n),
		Buttons:       []string{"取消", "全部暂存并提交"},
		DefaultButton: 1,
		CancelButton:  0,
	})
	return err == nil && res.Button == 1
}
