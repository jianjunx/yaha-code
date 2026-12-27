package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
		var refs workspace.BranchList
		if st.Repo && full {
			log, _ = workspace.Log(ctx, st.Root, 15)
			refs, _ = workspace.ReadBranches(ctx, st.Root)
		}
		a.post(func() {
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
			a.checkUpstream()
			if full {
				if !slices.Equal(a.gitLog, log) {
					a.gitLog = log
					a.live.gitHistory.refresh()
				}
				a.branches, a.remotes, a.branchTips = refs.Local, refs.Remote, refs.Tips
			}
			a.markChanges()
			a.live.git.refresh()
			if a.gitPending {
				a.readGit(a.gitPendingFull)
			}
		})
	}()
}

// Index files and their ancestors once per Git update. A folder row should
// never scan every changed path to decide whether it needs a dot.
func (a *App) markChanges() {
	clear(a.gitMarks)
	clear(a.gitDirs)
	if !a.git.Repo {
		return
	}
	if a.gitMarks == nil {
		a.gitMarks = make(map[string]workspace.Change, a.changeCount())
	}
	if a.gitDirs == nil {
		a.gitDirs = make(map[string]bool)
	}
	add := func(c workspace.Change, staged, untracked bool) {
		path := filepath.Join(a.git.Root, c.Path)
		if staged && a.gitMarks[path].Staged {
			return
		}
		c.Staged = staged
		c.Untracked = untracked
		a.gitMarks[path] = c
		// A previously visited parent already has all its ancestors marked.
		for dir := filepath.Dir(path); !a.gitDirs[dir]; dir = filepath.Dir(dir) {
			a.gitDirs[dir] = true
			if dir == a.git.Root {
				break
			}
		}
	}
	for _, ch := range a.git.Staged {
		add(ch, true, false)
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
func (a *App) gitBody() {
	if a.git.Root == "" {
		ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 18), s.Gap(6)).Children(func() {
			ui.Spinner().Style(s.FontSize(12), s.TextColor(design.Faint))
			ui.Text("正在读取仓库…").Style(s.FontSize(11.5), s.TextColor(design.Muted))
		})
		return
	}
	if _, err := os.Stat(a.git.Root); err != nil {
		ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 20), s.Gap(8)).Children(func() {
			ui.Icon(kit.Alert).Style(s.FontSize(20), s.TextColor(design.Faint))
			ui.Text("这个工作目录不在了").Style(s.FontSize(12.5), s.TextColor(design.Text), s.TextAlign(s.Center))
			ui.Text(a.git.Root).Style(s.FontSize(10.2), s.TextColor(design.Faint), s.TextAlign(s.Center), s.MaxLines(2))
			kit.PrimaryButton("选择文件夹", a.action(a.pickFolder))
		})
		return
	}
	if !a.git.Repo {
		ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 20), s.Gap(8)).Children(func() {
			ui.Icon(kit.GitBranch).Style(s.FontSize(22), s.TextColor(design.Faint))
			ui.Text("这里还不是 Git 仓库").Style(s.FontSize(12.5), s.TextColor(design.Text), s.TextAlign(s.Center))
			ui.Text(filepath.Base(a.git.Root)).Style(s.FontSize(10.5), s.TextColor(design.Faint), s.TextAlign(s.Center), s.SingleLine(true))
			kit.PrimaryButton("初始化仓库", a.action(a.initRepo))
		})
		return
	}
	ui.Column().Style(s.Height(0), s.Grow(1)).Children(func() {
		// Keep an open branch picker's anchor alive as the results change.
		if a.gitQuick != nil {
			a.gitBranchRow()
		} else {
			a.live.git.show(a.gitBranchRow)
		}
		kit.Hairline()
		a.commitBox()
		kit.Hairline()
		a.live.git.show(a.gitResults)
		a.live.gitHistory.show(a.gitHistory)
	})
}

func (a *App) gitResults() {
	if !a.git.Dirty() {
		ui.Column().Style(s.Padding(14, 8), s.Gap(4)).Children(func() {
			ui.Text("没有未提交的改动").Style(s.FontSize(11.5), s.TextColor(design.Muted))
		})
		ui.Box().Style(s.Grow(1))
	} else {
		a.live.gitChanges.show(a.gitChangeList)
	}
}

// gitBranchRow shows the current branch, its divergence, and the applicable remote actions.
func (a *App) gitBranchRow() {
	st := a.git
	row := ui.Row().Style(s.Height(29), s.Padding(0, 7, 0, 5), s.Gap(2), s.Align(s.Center))
	hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
	row.Children(func() {
		pick := ui.ButtonBase().Style(s.Grow(1), s.Height(24), s.Gap(5), s.Justify(s.Start), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer), s.Align(s.Center))
		pick.Children(func() {
			ui.Icon(kit.GitBranch).Style(s.FontSize(14), s.TextColor(design.AccentInk), s.NoShrink(true))
			ui.Text(st.Branch).Style(s.Font(design.Mono), s.FontSize(11.5), s.FontWeight(500), s.TextColor(design.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
			if st.Ahead > 0 {
				gitBranchCount(kit.ArrowUp, design.RedInk, st.Ahead, "未推送")
			}
			if st.Behind > 0 {
				gitBranchCount(kit.ArrowDown, design.GreenInk, st.Behind, "可拉取")
			}
		})
		tip := "当前分支 · 点击选择本地或远程分支"
		if st.Upstream != "" {
			tip += " · 上游 " + st.Upstream
		}
		pick.Label("切换分支").Ref(&a.branchAnchor).Tooltip(tip)
		pick.OnClick(a.action(func() {
			if a.gitQuick != nil && a.gitQuick.verb == "checkout" {
				a.closeGitQuick()
				return
			}
			a.openGitQuick("checkout")
		}))
		if a.gitBusy || a.gitRemoteBusy {
			ui.Spinner().Style(s.FontSize(10), s.TextColor(design.Faint), s.NoShrink(true))
		}
		busy := a.gitBusy || a.gitRemoteBusy || a.gitCheckoutBusy
		if st.Ahead > 0 {
			a.gitBranchAction(kit.Upload, "推送", busy, func() {
				a.gitRemote("推送", workspace.Push)
			})
		}
		if st.Behind > 0 {
			a.gitBranchAction(kit.Download, "拉取", busy, a.gitPull)
		}
		if st.Ahead > 0 && st.Behind > 0 {
			a.gitBranchAction(kit.Refresh, "同步", busy, func() {
				a.gitRemote("同步", workspace.Sync)
			})
		}
	})
}

func (a *App) gitBranchAction(icon *ui.SVG, label string, disabled bool, click func()) {

	b := kit.IconButtonSized(icon, 23, 14, design.Ink2, label, a.action(click)).
		Key("git-branch-action:" + label).Label(label).Disabled(disabled).Style(s.NoShrink(true))
	if !disabled {
		border := s.Of(s.BorderWidth(1), s.BorderColor(design.LineStrong))
		b.Style(s.Hover(border), s.Focused(border))
	}
}

func gitBranchCount(icon *ui.SVG, color s.Color, count int, label string) {
	ui.Row().Style(s.Gap(1), s.Align(s.Center), s.NoShrink(true)).Label(fmt.Sprintf("%d 个%s的提交", count, label)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(12), s.TextColor(color))
		ui.Text(fmt.Sprint(count)).Style(s.Font(design.Mono), s.FontSize(11), s.TextColor(color), s.SingleLine(true))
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
func (a *App) gitChangeList() {
	rows := a.gitEntries()
	key := func(row gitEntry) string {
		if row.head {
			return "section:" + string(rune('0'+row.group)) + string(rune(row.group))
		}
		return "change:" + string(rune('0'+row.group)) + ":" + row.ch.Path
	}
	list := ui.List(rows, key, func(row gitEntry, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {

			if row.head {
				a.gitSectionHead(row.group, row.count)
				return
			}
			a.gitRow(row.ch, row.group)
		})
	}).Style(s.Height(0), s.Grow(1), s.Width(s.Fill), s.Padding(2, 2, 8, 4))
	list.ScrollbarStyle(design.PaneScrollbar)
	trackPanelList(&a.gitList, list)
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
func (a *App) gitSectionHead(group gitGroup, count int) {
	items := a.gitGroupItems(group)
	title := gitSectionTitle(group)
	folded := a.gitFolded[group]
	head := ui.ButtonBase().Style(s.Height(28), s.Padding(0, 5), s.Gap(4), s.Width(s.Fill), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer), s.Align(s.Center))
	hoverSurface(head, s.Transparent, design.Hover, design.Hover2)
	head.Children(func() {
		chev := ui.Icon(kit.ChevronRight).Style(s.FontSize(panelChevronSize), s.TextColor(design.Faint))
		if !folded {
			chev.Style(s.Rotate(90))
		}
		ui.Text(title).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(design.Muted), s.SingleLine(true), s.Grow(1))
		a.gitSectionActions(items, group)
		kit.Tag(fmt.Sprint(len(items)), design.Ink3, design.Inset)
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
		a.live.gitChanges.refresh()
	})
}

// gitSectionActions is the row of buttons beside a section's name: what the
// group's rows all offer at once.
func (a *App) gitSectionActions(items []workspace.Change, group gitGroup) {
	paths := make([]string, 0, len(items))
	for _, ch := range items {
		paths = append(paths, ch.Path)
	}
	if group == gitStaged {
		a.gitBulk(kit.Minus, "全部取消暂存", func() {
			a.stagePaths(paths, false)
		})
		return
	}
	a.gitBulk(kit.Check, "全部暂存", func() {
		a.stagePaths(paths, true)
	})
	a.gitBulk(kit.Undo, "全部丢弃…", func() {
		a.discardPaths(paths)
	})
}

// gitBulk is one bulk action on a section's header: quiet until the header
// is under the pointer, so the list stays calm.
func (a *App) gitBulk(ic *ui.SVG, tip string, onClick func()) {
	b := ui.ButtonBase().Style(s.Width(22), s.Height(22), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).KeepFocus()
	hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		hover := ui.NewSignal(false)
		b.OnHover(hover.Set)
		ui.Icon(ic).Style(s.FontSize(panelActionIconSize), s.TextColor(design.Ink3), s.When(hover, s.TextColor(design.Ink)))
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
func (a *App) gitRow(ch workspace.Change, group gitGroup) {
	staged := group == gitStaged
	row := ui.ButtonBase().Style(s.Height(24), s.Width(s.Fill), s.Radius(design.RadiusControl), s.Padding(0, 5, 0, 6), s.Gap(5), s.Cursor(s.CursorPointer), s.Align(s.Center))
	hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
	dir, name := filepath.Split(ch.Path)
	// The name keeps most of the row, but a long one ellipsizes instead of
	// pushing the folder and the letter out of it.
	nameW := a.panelWidth() * .58
	row.Children(func() {
		ui.Image(kit.FileGlyph(name)).Style(s.Width(panelFileIconSize), s.Height(panelFileIconSize), s.NoShrink(true))
		ui.Text(name).Style(s.Font(design.Mono), s.FontSize(11), s.TextColor(design.Text), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(nameW))
		if dir != "" {
			ui.Text(strings.TrimSuffix(dir, "/")).Style(s.Font(design.Mono), s.FontSize(9.8), s.TextColor(design.Faint), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1))
		} else {
			ui.Spacer().Style(s.Grow(1))
		}
		hover := ui.NewSignal(false)
		row.OnHover(hover.Set)
		ui.Show(hover, func() {
			tip := "暂存"
			ic := kit.Plus
			if staged {
				tip, ic = "取消暂存", kit.Minus
			}
			kit.IconButtonSized(ic, 22, panelActionIconSize, design.Ink3, tip, func() {
				a.guardClick()
				a.stage(ch, !staged)
			})
			if !staged {
				kit.IconButtonSized(kit.Undo, 22, panelActionIconSize, design.Ink3, "丢弃改动", func() {
					a.guardClick()
					a.discard(ch)
				}).Label("丢弃改动")
			}
		}, func() {
			ui.Text(ch.Letter()).Style(s.Font(design.Mono), s.FontSize(10.5), s.FontWeight(600), s.TextColor(changeColor(ch)))
		})
	})
	row.Label(ch.Path)
	row.Tooltip(ch.Path)
	row.OnClick(a.action(func() {
		if a.clickGuarded() {
			return
		}
		a.openDiffTab(ch, staged)
	}))
	row.PopoverMenu(func(m *ui.Menu) {
		if staged {
			m.Item("取消暂存").OnClick(func() { a.stage(ch, false) })
		} else {
			m.Item("暂存").OnClick(func() { a.stage(ch, true) })
		}
		m.Item("查看改动").OnClick(a.action(func() {
			a.openDiffTab(ch, staged)
		}))
		m.Item("打开文件").OnClick(a.action(func() {
			a.openFileTab(filepath.Join(a.git.Root, ch.Path), 0)
		}))
		m.Separator()
		m.Item(revealFileLabel()).OnClick(func() {
			a.revealFile(filepath.Join(a.git.Root, ch.Path))
		})
		m.Item("复制路径").OnClick(func() { a.copyToClipboard(ch.Path, "已复制路径") })
		if !staged {
			m.Item("丢弃改动…").OnClick(func() { a.discard(ch) })
		}
	})
}

// gitHistory is the recent commits, each opening its patch in a tab.
func (a *App) gitHistory() {
	if len(a.gitLog) == 0 {
		return
	}
	kit.Hairline()
	ui.Column().Key("git-history").Label("最近提交区域").Style(s.Width(s.Fill), s.MaxHeight(300), s.Overflow(s.Clip)).Children(func() {
		head := ui.ButtonBase().Style(s.Height(28), s.MinHeight(28), s.NoShrink(true), s.Width(s.Fill), s.Padding(4, 7), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Radius(design.RadiusChip)).Label("最近提交")

		hoverSurface(head, s.Transparent, design.Hover, design.Hover2)
		head.Children(func() {
			chev := ui.Icon(kit.ChevronRight).Style(s.FontSize(panelChevronSize), s.TextColor(design.Faint))
			if a.gitHistoryOpen {
				chev.Style(s.Rotate(90))
			}
			ui.Text("最近提交").Style(s.FontSize(11), s.FontWeight(600), s.TextColor(design.Muted), s.Grow(1))
			kit.Tag(fmt.Sprint(len(a.gitLog)), design.Ink3, design.Inset)
		})
		head.OnClick(a.live.gitHistory.action(func() {
			a.gitHistoryOpen = !a.gitHistoryOpen
			a.saveState()
		}))
		if !a.gitHistoryOpen {
			return
		}
		ui.ScrollView().TrackScroll(scrollState(&a.gitHistoryScroll)).Style(s.Width(s.Fill), s.MaxHeight(272), s.Shrink(1)).ScrollbarStyle(design.PaneScrollbar).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {

				for _, entry := range a.gitLog {
					e := entry
					row := ui.ButtonBase().Style(s.Height(27), s.Width(s.Fill), s.Radius(design.RadiusChip), s.Padding(0, 7), s.Gap(6), s.Cursor(s.CursorPointer), s.Align(s.Center))
					hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
					row.Children(func() {
						ui.Text(e.Short).Style(s.Font(design.Mono), s.FontSize(9.8), s.TextColor(design.Faint), s.Width(48))
						ui.Text(e.Subject).Style(s.FontSize(11), s.TextColor(design.Ink2), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1))
						ui.Text(relativeTime(e.When)).Style(s.FontSize(9.5), s.TextColor(design.Faint), s.SingleLine(true))
					})
					row.Label(e.Subject)
					row.Tooltip(e.Subject + " · " + e.Author)
					row.OnClick(a.action(func() { a.openCommitTab(e) }))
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
			a.post(func() { a.setNotice("暂存失败：" + shortErr(err.Error())) })
			return
		}
		a.post(a.refreshGit)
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
func (a *App) commitBox() {
	ui.Column().Style(s.Padding(9, 9), s.Gap(6)).Children(func() {
		placeholder := func() string {
			a.live.git.read()
			if a.git.Branch != "" {
				return fmt.Sprintf("提交信息（↵ 在 “%s” 提交）", a.git.Branch)
			}
			return "提交信息（↵ 提交）"
		}
		draft := a.inputSignal(&a.commitDraft)
		ui.Row().Style(s.Height(30), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 2, 0, 8), s.Gap(3),
			s.Radius(design.RadiusControl), s.Background(design.Surface), s.BorderWidth(1), s.BorderColor(design.LineStrong),
			s.FocusWithin(s.BorderColor(design.Focus))).Children(func() {
			f := ui.TextInputBase(draft).Placeholder(placeholder)
			f.Style(s.FontSize(12), s.Height(28), s.Width(0), s.Grow(1), s.TextColor(design.Text), s.PlaceholderColor(design.Ink3))
			f.OnChange(a.cancelCommitGeneration)
			ui.Watch(f.Composing, func(marked, _ bool) {
				if marked {
					a.cancelCommitGeneration()
				}
			})
			f.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyEnter:
					a.commitDraft = k.Text()
					a.commit()
					a.refresh()
					return true
				case ui.KeyEscape:
					if a.commitGen != nil {
						a.cancelCommitGeneration()
						return true
					}
					k.SetText("")
					a.commitDraft = ""
					return true
				}
				return false
			})
			ui.Dynamic(func() {
				a.live.commitMessage.read()
				a.live.git.read()
				a.generateCommitButton()
			})
		})
		ui.Dynamic(func() { draft.Get(); a.live.git.read(); a.live.commitMessage.read(); a.commitButton() })
	})
}

// commitButton is the full-width button under the message, carrying the
// number of files the commit will record.
func (a *App) commitButton() {
	can := a.canCommit()
	b := ui.ButtonBase().Style(s.Height(30), s.Width(s.Fill), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer))
	if can {
		hoverSurface(b, design.Accent, design.AccentHover, design.AccentPressed)
		b.Style(s.Pressed(s.Scale(.99)))
	} else {
		b.Style(s.Background(design.Field))
	}
	b.Children(func() {
		fg := design.OnAccent
		if !can {
			fg = design.Faint
		}
		ui.Icon(kit.Check).Style(s.FontSize(panelActionIconSize), s.TextColor(fg))
		label := "提交"
		if n := len(a.git.Staged); n > 0 {
			label = fmt.Sprintf("提交（%d）", n)
		} else if a.git.Dirty() {
			label = fmt.Sprintf("全部暂存并提交（%d）", len(a.git.Changed)+len(a.git.Untracked))
		}
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(fg))
	})
	b.Label("提交")
	if a.gitBusy {
		b.Label("正在提交")
	}
	b.OnClick(a.action(a.commit))
	b.Disabled(!can)
}

// canCommit reports whether the box has what a commit needs: somewhere
// to put the message, and something to record — staged, or ready to stage.
func (a *App) canCommit() bool {
	return a.commitGen == nil && a.git.Repo && a.git.Dirty() && strings.TrimSpace(a.commitDraft) != "" && !a.gitBusy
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
		if len(st.Staged) == 0 {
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
