package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// gitQuick is the card the panel opens to pick or name a branch: a field
// that filters — or names — and the branches the field leaves under it.
type gitQuick struct {
	field *ui.TextInputElement
	verb  string // checkout, new, rename, merge, delete
	value string
	sel   int
	// base is the branch a merge would land on, for the card's title.
	base string
}

// picks reports whether the verb chooses among branches that already
// exist, rather than naming a new one.
func (q *gitQuick) picks() bool {
	return q.verb != "new" && q.verb != "rename"
}

func gitQuickTitle(q *gitQuick) string {
	switch q.verb {
	case "new":
		return "新建分支"
	case "rename":
		return "重命名当前分支"
	case "merge":
		return "合并到 " + q.base
	case "delete":
		return "删除分支"
	}
	return "切换到分支"
}

// gitMenu is the panel's "…" menu: the remote's business, the branches,
// and the one-call operations on the whole index.
func (a *App) gitMenu(m *ui.Menu) {
	st := a.git
	if !st.Repo {
		m.Item("这里还不是 Git 仓库").Disabled(true)
		m.Item("初始化仓库").OnClick(a.action(func() {
			a.initRepo()
		}))
		return
	}
	a.gitSyncMenu(m)
	m.Separator()
	a.gitBranchMenu(m)
	m.Separator()
	a.gitChangeMenu(m)
	m.Separator()
	m.Item("在终端中打开").OnClick(a.action(func() {
		a.openInTerminal(st.Root)
	}))
	m.Item(revealFileLabel()).OnClick(a.action(func() {
		a.revealFile(st.Root)
	}))
}

// gitSyncMenu is the remote's side of the panel: what comes down, what
// goes up, and the fetch that only reads the remote's refs.
func (a *App) gitSyncMenu(m *ui.Menu) {
	st := a.git
	busy := a.gitRemoteBusy
	trailing := upstreamTrailing(st)
	pull := m.Item("拉取").Disabled(busy || st.Upstream == "")
	pull.OnClick(a.action(func() { a.gitPull() }))
	push := m.Item("推送").Disabled(busy || st.Branch == "")
	if st.Upstream == "" {
		push.Trailing("发布")
	} else {
		push.Trailing(trailing)
	}
	push.OnClick(a.action(func() { a.gitRemote("推送", workspace.Push) }))
	syncItem := m.Item("同步").Disabled(busy || st.Upstream == "")
	syncItem.OnClick(a.action(func() { a.gitRemote("同步", workspace.Sync) }))
	m.Item("抓取").Disabled(busy).OnClick(a.action(func() {
		a.gitRemote("抓取", func(ctx context.Context, st workspace.Status) (string, error) {
			return workspace.Fetch(ctx, st.Root)
		})
	}))
}

func (a *App) gitPull() {
	a.gitRemote("拉取", func(ctx context.Context, st workspace.Status) (string, error) {
		return workspace.Pull(ctx, st.Root)
	})
}

// upstreamTrailing is the divergence an editor writes beside pull and
// push: how far the branch is ahead and behind its upstream.
func upstreamTrailing(st workspace.Status) string {
	var parts []string
	if st.Ahead > 0 {
		parts = append(parts, fmt.Sprintf("↑%d", st.Ahead))
	}
	if st.Behind > 0 {
		parts = append(parts, fmt.Sprintf("↓%d", st.Behind))
	}
	return strings.Join(parts, " ")
}

// gitBranchMenu is the branch's side: switching, starting one, renaming
// the current one, and removing or merging the others. The four that name
// a branch open the card, which filters better than a long submenu does.
func (a *App) gitBranchMenu(m *ui.Menu) {
	st := a.git
	moreLocal := len(a.branches) > 1
	anyOther := moreLocal || len(a.remotes) > 0
	m.Item("切换分支…").Disabled(!anyOther).OnClick(a.action(func() {
		a.openGitQuick("checkout")
	}))
	m.Item("新建分支…").OnClick(a.action(func() {
		a.openGitQuick("new")
	}))
	m.Item("重命名当前分支…").Disabled(st.Branch == "").OnClick(a.action(func() {
		a.openGitQuick("rename")
	}))
	m.Item("合并分支…").Disabled(!moreLocal).OnClick(a.action(func() {
		a.openGitQuick("merge")
	}))
	m.Item("删除分支…").Disabled(!moreLocal).OnClick(a.action(func() {
		a.openGitQuick("delete")
	}))
}

// gitChangeMenu is what the "…" menu offers on the whole working tree,
// beside the per-group buttons in the section headers.
func (a *App) gitChangeMenu(m *ui.Menu) {
	st := a.git
	stageAll := m.Item("全部暂存").Disabled(len(st.Changed)+len(st.Untracked) == 0)
	stageAll.OnClick(a.action(func() { a.stagePaths(a.unstagedPaths(), true) }))
	unstageAll := m.Item("全部取消暂存").Disabled(len(st.Staged) == 0)
	unstageAll.OnClick(a.action(func() { a.stagePaths(a.stagedPaths(), false) }))
	m.Item("全部丢弃…").Danger().Disabled(len(st.Staged)+len(st.Changed)+len(st.Untracked) == 0).OnClick(a.action(func() {
		a.discardPaths(a.discardablePaths())
	}))
}

func (a *App) stagedPaths() []string {
	out := make([]string, 0, len(a.git.Staged))
	for _, ch := range a.git.Staged {
		out = append(out, ch.Path)
	}
	return out
}

func (a *App) unstagedPaths() []string {
	out := make([]string, 0, len(a.git.Changed)+len(a.git.Untracked))
	for _, ch := range a.git.Changed {
		out = append(out, ch.Path)
	}
	for _, ch := range a.git.Untracked {
		out = append(out, ch.Path)
	}
	return out
}

// discardablePaths includes tracked changes and untracked files.
func (a *App) discardablePaths() []string {
	out := make([]string, 0, len(a.git.Staged)+len(a.git.Changed)+len(a.git.Untracked))
	out = append(out, a.stagedPaths()...)
	for _, ch := range a.git.Changed {
		out = append(out, ch.Path)
	}
	for _, ch := range a.git.Untracked {
		out = append(out, ch.Path)
	}
	return out
}

// gitRemote runs a pull, push, sync, or fetch away from the UI thread and
// reports what Git said. The commit box stays usable meanwhile: the
// remote's business never blocks the index's.
func (a *App) gitRemote(label string, run func(ctx context.Context, st workspace.Status) (string, error)) {
	root := a.workdir()
	jobs := a.gitJobsFor(root)
	st := a.git
	if !st.Repo || a.gitRemoteBusy {
		return
	}
	a.gitRemoteBusy = true
	jobs.remote = true
	a.setNotice(label + "中…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := run(ctx, st)
		a.update(func() {
			jobs.remote = false
			if root != a.workdir() {
				return
			}
			a.gitRemoteBusy = false
			if err != nil {
				a.setNotice(label + "失败：" + firstLineOf(strings.TrimSpace(err.Error())))
				a.refreshGit()
				return
			}
			msg := firstLineOf(strings.TrimSpace(out))
			if msg == "" {
				msg = label + "完成"
			}
			a.setNotice(msg)
			a.refreshGit()
		})
	}()
}

// gitBranchOp runs one branch command and refreshes what it changed: the
// panel, the tree, and any diff tab whose side is now another commit.
func (a *App) gitBranchOp(label string, run func(ctx context.Context) error, done string) {
	if a.gitBusy {
		return
	}
	a.gitBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := run(ctx)
		a.update(func() {
			a.gitBusy = false
			if err != nil {
				a.setNotice(label + "失败：" + firstLineOf(strings.TrimSpace(err.Error())))
				a.refreshGit()
				return
			}
			a.setNotice(done)
			a.closeDiffTabs()
			a.refreshTree(a.workdir())
			a.refreshGit()
		})
	}()
}

func (a *App) mergeBranch(branch string) {
	root := a.git.Root
	a.gitBranchOp("合并 "+branch, func(ctx context.Context) error {
		_, err := workspace.Merge(ctx, root, branch)
		return err
	}, "已合并 "+branch)
}

// deleteBranch asks before removing a branch, and asks a second time when
// Git refuses because the branch carries commits no other branch has.
func (a *App) deleteBranch(branch string) {
	root := a.git.Root
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "删除分支",
			Message:            "删除分支 " + branch + "？",
			Detail:             "这个分支的引用会被删除，提交本身留在仓库里，直到被清理。",
			Buttons:            []string{"取消", "删除"},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := workspace.DeleteBranch(ctx, root, branch, false); err == nil {
			a.update(func() {
				a.setNotice("已删除分支 " + branch)
				a.refreshGit()
			})
			return
		}
		force, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "分支还没合并",
			Message:            branch + " 上有别的分支没有的提交",
			Detail:             "仍然删除会丢掉这些提交的最后一个引用。要强制删除吗？",
			Buttons:            []string{"取消", "强制删除"},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || force.Button != 1 {
			return
		}
		if err := workspace.DeleteBranch(ctx, root, branch, true); err != nil {
			a.update(func() {
				a.setNotice("删除失败：" + firstLineOf(strings.TrimSpace(err.Error())))
			})
			return
		}
		a.update(func() {
			a.setNotice("已强制删除分支 " + branch)
			a.refreshGit()
		})
	}()
}

func (a *App) openGitQuick(verb string) {
	q := &gitQuick{verb: verb}
	if verb == "rename" {
		q.value = a.git.Branch
	}
	if verb == "merge" {
		q.base = a.git.Branch
	}
	a.gitQuick = q
	a.gitQuickOpen = true
	if verb == "checkout" {
		// The picker is about where else the tree could be: re-read the
		// refs, so a branch pushed since the last status shows up.
		a.loadBranches()
	}
}

// loadBranches re-reads the local and remote branch names without running
// a whole status refresh, which would also churn the index and the diff.
func (a *App) loadBranches() {
	project := a.workdir()
	root := a.git.Root
	if root == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		refs, err := workspace.ReadBranches(ctx, root)
		if err != nil {
			return
		}
		a.update(func() {
			if project != a.workdir() {
				return
			}
			a.branches, a.remotes, a.branchTips = refs.Local, refs.Remote, refs.Tips
		})
	}()
}

func (a *App) closeGitQuick() {
	a.gitQuick = nil
	a.gitQuickOpen = false
}

// gitQuickItem is one row of the card: a local branch, a remote-tracking
// one, or — when the filter names nothing that exists — the offer to start
// a branch by that name.
type gitQuickItem struct {
	name   string
	remote bool
	create bool
}

// gitQuickItems is what the card lists, in the order it lists them: the
// local branches, then the remote's, each under the filter. Switching is
// the only verb that offers the remote's branches — merging or deleting one
// is a local affair — and the only one that starts a new branch.
func (a *App) gitQuickItems(q *gitQuick) []gitQuickItem {
	if !q.picks() {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(q.value))
	match := func(name string) bool {
		return filter == "" || strings.Contains(strings.ToLower(name), filter)
	}
	var out []gitQuickItem
	for _, name := range a.branches {
		if name == a.git.Branch && q.verb != "checkout" {
			continue
		}
		if match(name) {
			out = append(out, gitQuickItem{name: name})
		}
	}
	if q.verb == "checkout" {
		for _, name := range a.remotes {
			if match(name) {
				out = append(out, gitQuickItem{name: name, remote: true})
			}
		}
		if named := strings.TrimSpace(q.value); len(out) == 0 && gitBranchNameOK(named) {
			out = append(out, gitQuickItem{name: named, create: true})
		}
	}
	return out
}

// gitBranchNameOK reports whether a typed name could be a branch: Git
// refuses spaces and these punctuation marks, and so does this check, so
// the card never offers a create that the command would reject.
func gitBranchNameOK(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") {
		return false
	}
	return !strings.ContainsAny(name, " \t~^:?*[\\")
}

// gitQuickSelected is the row the keyboard would act on: the highlighted
// item, or the first one once a filter has narrowed the list under it.
func (a *App) gitQuickSelected(q *gitQuick) (gitQuickItem, bool) {
	items := a.gitQuickItems(q)
	if len(items) == 0 {
		return gitQuickItem{}, false
	}
	sel := q.sel
	if sel < 0 || sel >= len(items) {
		sel = 0
	}
	return items[sel], true
}

// gitQuickConfirm runs the card's verb on what it has: the name typed, or
// the branch under the highlight.
func (a *App) gitQuickConfirm() {
	q := a.gitQuick
	if q == nil {
		return
	}
	if !q.picks() {
		name := strings.TrimSpace(q.value)
		if name == "" {
			return
		}
		if !gitBranchNameOK(name) {
			a.setNotice("分支名不能含空格或 ~ ^ : ? * [ \\")
			return
		}
		root := a.git.Root
		switch q.verb {
		case "new":
			a.closeGitQuick()
			a.gitBranchOp("新建分支", func(ctx context.Context) error {
				return workspace.CreateBranch(ctx, root, name)
			}, "已切到新分支 "+name)
		case "rename":
			from := a.git.Branch
			if name == from {
				a.closeGitQuick()
				return
			}
			a.closeGitQuick()
			a.gitBranchOp("重命名分支", func(ctx context.Context) error {
				return workspace.RenameBranch(ctx, root, from, name)
			}, "已重命名为 "+name)
		}
		return
	}
	it, ok := a.gitQuickSelected(q)
	if !ok {
		return
	}
	a.gitQuickAct(q.verb, it)
}

func (a *App) gitQuickAct(verb string, it gitQuickItem) {
	a.closeGitQuick()
	if it.create {
		root := a.git.Root
		a.gitBranchOp("新建分支", func(ctx context.Context) error {
			return workspace.CreateBranch(ctx, root, it.name)
		}, "已切到新分支 "+it.name)
		return
	}
	switch verb {
	case "checkout":
		a.checkout(it.name)
	case "merge":
		a.mergeBranch(it.name)
	case "delete":
		a.deleteBranch(it.name)
	}
}

// gitQuickCard is the picker as a dropdown: it hangs off the branch row,
// the field at its top, the branches under it, the keys at the bottom. A
// press anywhere else, a second press on the row, or Escape puts it away,
// and the press that dismissed it still lands where it was aimed.
func (a *App) gitQuickCard() {

	q := a.gitQuick
	if q == nil {
		return
	}
	anchor := a.branchAnchor
	if !a.gitQuickOpen || !anchor.Valid() {
		a.closeGitQuick()
		return
	}
	w := a.panelWidth() - 16
	open := ui.NewSignal(a.gitQuickOpen)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v && a.gitQuick == q {
			a.closeGitQuick()
			a.refresh()
		}
	})
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(s.Width(w), s.Overflow(s.Clip))
		panel = design.Popover(panel)
		panel.Children(func() {
			// Switching hangs off the branch row itself, so the card needs
			// no title: the field says what it filters. The verbs that name
			// a branch keep theirs, which states what will happen to it.
			if q.verb != "checkout" {
				a.gitQuickHeader()
				kit.Hairline()
			}
			ui.Column().Style(s.Padding(8, 0, 8, 0), s.Gap(5)).Children(func() {
				// Filter only the results so typing keeps the input and its IME session.
				query := a.inputSignal(&q.value)
				selection := ui.NewSignal(q.sel)
				ui.Column().Style(s.Padding(0, 8, 0, 8)).Children(func() { a.gitQuickField(query, selection) })
				ui.Dynamic(func() {
					a.live.git.read()
					q.value, q.sel = query.Get(), selection.Get()
					if q.picks() {
						a.gitQuickList()
					}
					a.gitQuickHint()
				})
			})
		})
	})
	if !a.gitQuickOpen {
		a.gitQuick = nil
	}
}

func (a *App) gitQuickHeader() {
	ui.Row().Style(s.Padding(8, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Icon(kit.GitBranch).Style(s.FontSize(11), s.TextColor(design.AccentInk))
		ui.Text(gitQuickTitle(a.gitQuick)).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(design.Ink), s.Grow(1), s.SingleLine(true))
	})
}

func (a *App) gitQuickAction(icon *ui.SVG, label, verb string, disabled bool) {

	row := ui.ButtonBase().Key("git-quick-action:"+verb).Style(s.Height(24), s.Width(s.Fill), s.Padding(0, 6, 0, 6), s.Gap(6), s.Radius(design.RadiusChip), s.Justify(s.Start), s.Align(s.Center)).Label(label).Disabled(disabled)
	color := design.Text
	if disabled {
		color = design.Faint
	} else {
		row.Style(s.Cursor(s.CursorPointer))
		hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
	}
	row.Children(func() {
		ui.Icon(icon).Style(s.FontSize(10.5), s.TextColor(color))
		ui.Text(label).Style(s.FontSize(11.5), s.TextColor(color))
	})
	row.OnClick(a.action(func() { a.openGitQuick(verb) }))
}

func (a *App) gitQuickField(query *ui.Signal[string], selection *ui.Signal[int]) {

	q := a.gitQuick

	f := ui.TextInputBase(query)
	f.Key("git-quick-field:"+q.verb).Style(s.FontSize(11.5), s.Height(26), s.Padding(0, 7, 0, 7), s.Radius(design.RadiusControl), s.Background(design.Field), s.BorderWidth(1), s.BorderColor(design.LineStrong), s.TextColor(design.Text), s.PlaceholderColor(design.Ink3), s.Width(s.Fill))
	if q.verb == "merge" {
		f.Placeholder("筛选本地分支…")
	} else if q.picks() {
		f.Placeholder("筛选本地与远程分支…")
	} else {
		f.Placeholder("分支名")
	}
	f.Focus()
	if previous := q.field; previous != nil && previous.Valid() {
		f.SetTextSelection(previous.TextSelection())
	}
	q.field = f
	ui.OnCleanup(func() {
		if q.field == f {
			q.field = nil
		}
	})
	f.OnChange(func() { selection.Set(0) })
	f.OnTextKey(func(k ui.TextKey) bool {
		switch k.Key {
		case ui.KeyEnter:
			q.value = k.Text()
			a.gitQuickConfirm()
			a.refresh()
			return true
		case ui.KeyEscape:
			a.closeGitQuick()
			a.refresh()
			return true
		case ui.KeyUp:
			selection.Set(q.sel - 1)
			return true
		case ui.KeyDown:
			selection.Set(q.sel + 1)
			return true
		}
		return false
	})
}

func (a *App) gitQuickList() {
	q := a.gitQuick
	items := a.gitQuickItems(q)
	actions := q.verb == "checkout" && strings.TrimSpace(q.value) == ""
	if len(items) == 0 && !actions {
		ui.Text("没有匹配的分支").Style(s.FontSize(11), s.TextColor(design.Faint), s.Padding(5, 10, 5, 10))
		return
	}
	if q.sel >= len(items) {
		q.sel = len(items) - 1
	}
	if q.sel < 0 {
		q.sel = 0
	}
	// The current branch is where the keyboard already is: the highlight
	// starts on the first other one, so ↵ goes somewhere.
	if q.verb == "checkout" && q.sel == 0 && len(items) > 0 && items[0].name == a.git.Branch {
		for i, it := range items {
			if it.name != a.git.Branch {
				q.sel = i
				break
			}
		}
	}
	ui.ScrollView().Style(s.MaxHeight(240)).Children(func() {
		ui.Column().Style(s.Padding(0, 8, 0, 8), s.Gap(1)).Children(func() {
			if actions {
				a.gitQuickAction(kit.Plus, "创建分支", "new", false)
				a.gitQuickAction(kit.GitBranch, "合并…", "merge", len(a.branches) < 2)
				if len(items) > 0 {
					kit.Hairline()
				}
			}
			nameInk, selectedInk := s.Hex("#141922"), s.Hex("#104689")
			if design.DarkMode() {
				nameInk, selectedInk = s.Hex("#f6f8fa"), s.Hex("#c4e1ff")
			}
			remoteHead := false

			for i, it := range items {
				i, it := i, it
				if it.remote && !remoteHead {
					remoteHead = true
					ui.Text("远程").Style(s.FontSize(9.5), s.FontWeight(600), s.TextColor(design.Faint), s.Padding(3, 6, 3, 6))
				}
				tip, details := a.branchTips[it.name]
				height := float32(24)
				if details {
					height = 42
				}
				row := ui.ButtonBase().Style(s.Height(height), s.Width(s.Fill), s.Padding(0, 6, 0, 6), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer), s.Align(s.Center))
				color := nameInk
				if i == q.sel {
					row.Style(s.Background(design.AccentTint))
					color = selectedInk
				} else {
					hoverSurface(row, s.Transparent, design.Hover, design.Hover2)
				}
				summary := ""
				if details {
					summary = tip.Author + " • " + tip.Short + " • " + tip.Subject
					row.Tooltip(summary)
				}
				row.Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							icon, name := kit.GitBranch, it.name
							if it.create {
								icon, name = kit.Plus, "创建分支 "+name
							}
							ui.Icon(icon).Style(s.FontSize(10.5), s.TextColor(color), s.NoShrink(true))
							ui.Text(name).Style(s.Font(design.Mono), s.FontSize(11), s.FontWeight(600), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
							if details {
								ui.Text(relativeTime(tip.When)).Style(s.FontSize(10), s.TextColor(design.Ink3), s.NoShrink(true))
							}
							if !it.remote && it.name == a.git.Branch {
								ui.Box().Style(s.Grow(1))
								ui.Text("当前").Style(s.FontSize(9.5), s.TextColor(design.Faint), s.NoShrink(true))
							}
						})
						if details {
							ui.Text(summary).Style(s.FontSize(10.5), s.TextColor(design.Ink3), s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
						}
					})
				})
				row.Label(it.name)
				row.OnClick(a.action(func() { a.gitQuickAct(q.verb, it) }))
			}
		})
	})
}

func (a *App) gitQuickHint() {
	hint := "↵ 创建并切过去"
	switch a.gitQuick.verb {
	case "rename":
		hint = "↵ 改名"
	case "checkout":
		hint = "↵ 切换到选中的分支"
		if it, ok := a.gitQuickSelected(a.gitQuick); ok && it.create {
			hint = "↵ 创建分支并切过去"
		}
	case "merge":
		hint = "↵ 合并选中的分支"
	case "delete":
		hint = "↵ 删除选中的分支"
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(0, 10, 0, 10)).Children(func() {
		ui.Text(hint).Style(s.FontSize(10), s.TextColor(design.Faint), s.Grow(1))
		kit.Key("esc")
	})
}
