package agent

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A project is a folder. The window belongs to one at a time, and each one
// keeps its own strip of tabs, so coming back to a project brings back the
// files and conversations that were open there — and leaving it puts the
// tree, Git, search and the terminal on the project being entered.

// projectKey is how a folder is named in the state file.
func projectKey(path string) string {
	if path == "" {
		return "~"
	}
	return filepath.Clean(path)
}

// tabState is one tab as state.json keeps it: enough to open it again.
type tabState struct {
	Kind    string `json:"kind"` // thread | file
	ID      string `json:"id,omitempty"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	Wrap    bool   `json:"wrap,omitempty"`
	Preview bool   `json:"preview,omitempty"`
}

// projectTabs is the strip a project left behind, and the tab that was on
// screen in it; -1 means the project was left on a page. Expanded is the
// folders it had unfolded — a project remembers its own tree, not another
// one's.
type projectOptions struct {
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	Approval string `json:"approval"`
	Reviewer string `json:"reviewer"`
	Sandbox  string `json:"sandbox"`
	// Agent is the engine the new-task picker starts for this project.
	Agent      string `json:"agent,omitempty"`
	CodexSpeed string `json:"codexSpeed,omitempty"`
	// ClaudeMode is the permission mode the composer shows when Claude Code
	// answers; Codex keeps its own pair of policies beside it.
	DSHTeam       string                         `json:"dshTeam,omitempty"`
	DSHMode       string                         `json:"dshMode,omitempty"`
	ClaudeMode    string                         `json:"claudeMode,omitempty"`
	EngineChoices map[agentapi.Kind]engineChoice `json:"engineChoices,omitempty"`
}

type projectTabs struct {
	View     *projectViewState `json:"view,omitempty"`
	Options  *projectOptions   `json:"options,omitempty"`
	Tabs     []tabState        `json:"tabs"`
	Index    int               `json:"index"`
	Expanded []string          `json:"expanded,omitempty"`
}

// expandedUnder lists the folders open in one project.
func (a *App) expandedUnder(root string) []string {
	var out []string
	for p, open := range a.expanded {
		if !open {
			continue
		}
		if p == root || strings.HasPrefix(p, root+"/") {
			out = append(out, p)
		}
	}
	return out
}

// stashTabs puts the strip on screen away under its project.
func (a *App) stashTabs() {
	key := projectKey(a.cwd)
	a.projectTabs[key] = projectTabs{Tabs: a.snapshotTabs(), Index: a.tabIndex,
		Expanded: a.expandedUnder(key), Options: a.currentProjectOptions(), View: a.snapshotProjectView()}
}

// snapshotTabs turns the live strip into what state.json keeps. Diffs and
// commits stay out: they are views of a moment, not places to return to,
// and a temporary file tab is the next click's, not the next launch's.
func (a *App) snapshotTabs() []tabState {
	var out []tabState
	for _, t := range a.tabs {
		switch t.Kind {
		case TabThread:
			if t.S != nil && t.S.Info.ID != "" {
				out = append(out, tabState{Kind: "thread", ID: t.S.Info.ID})
			}
		case TabFile:
			out = append(out, tabState{Kind: "file", Path: t.Path, Line: t.Line,
				Wrap: t.Wrap, Preview: t.Preview})
		}
	}
	return out
}

// restoreTabs builds the live strip from what a project left behind.
func (a *App) restoreTabs(key string) { a.restoreProjectTabs(key, true) }

func (a *App) restoreProjectTabs(key string, activate bool) {
	a.tabs = nil
	a.tabIndex = -1
	a.current = nil
	a.lastThread = ""
	a.page = PageHome
	a.expanded = map[string]bool{}
	if saved, ok := a.projectTabs[key]; ok {
		// The tree comes back with the folders that were unfolded in this
		// project; the workspace reset keeps only these.
		for _, p := range saved.Expanded {
			if p == key || strings.HasPrefix(p, key+"/") {
				a.expanded[p] = true
			}
		}
		for _, ts := range saved.Tabs {
			switch ts.Kind {
			case "thread":
				if s := a.sessions[ts.ID]; s != nil {
					a.tabs = append(a.tabs, Tab{Kind: TabThread, S: s})
				}
			case "file":
				// A file that has gone since would only open on an error.
				if info, err := os.Stat(ts.Path); err != nil || info.IsDir() {
					continue
				}
				a.tabs = append(a.tabs, Tab{Kind: TabFile, Path: ts.Path, Line: ts.Line,
					Wrap: ts.Wrap, Preview: ts.Preview, Loading: true})
			}
		}
		if activate && saved.Index >= 0 && saved.Index < len(a.tabs) {
			a.tabIndex = saved.Index
		}
	}
	if a.tabIndex >= 0 {
		a.activateTab(a.tabIndex)
	}
}

func (a *App) currentProjectOptions() *projectOptions {
	// The active choice stays in the legacy fields. Snapshot the others for
	// the asynchronous state writer, without sharing a mutable map.
	others := maps.Clone(a.engineChoices)
	delete(others, a.agent)
	return &projectOptions{
		Model: a.model, Effort: a.effort, EngineChoices: others,
		Approval: a.approvalPolicy, Reviewer: a.approvalReviewer, Sandbox: a.sandbox,
		Agent: string(a.agent), CodexSpeed: a.codexSpeed, ClaudeMode: a.claudeMode, DSHMode: a.dshMode, DSHTeam: a.dshTeam,
	}
}

// Older projects left the reviewer empty until a permission was explicitly picked.
func (a *App) defaultApprovalReviewer() {
	if a.approvalReviewer == "" && a.approvalPolicy == "on-request" && a.sandbox == "workspace-write" {
		a.approvalReviewer = "auto_review"
	}
}

func (a *App) restoreProjectOptions(path string) {
	options := a.projectDefaults
	if saved, ok := a.projectTabs[projectKey(path)]; ok && saved.Options != nil {
		options = *saved.Options
	}
	a.engineChoices = make(map[agentapi.Kind]engineChoice, len(options.EngineChoices))
	maps.Copy(a.engineChoices, options.EngineChoices)
	a.model, a.effort = options.Model, options.Effort
	a.approvalPolicy, a.approvalReviewer, a.sandbox = options.Approval, options.Reviewer, options.Sandbox
	a.defaultApprovalReviewer()
	if options.Agent != "" {
		want := agentapi.Kind(options.Agent)
		if len(a.backends) == 0 {
			a.agent = want
		} else {
			kind := pickAgent(want, a.backends)
			if a.agent != kind || a.cli != a.backends[kind] {
				a.activateEngine(kind)
			}
			if kind != want {
				a.engineChoices[want] = engineChoice{Model: options.Model, Effort: options.Effort}
				choice := a.engineChoices[kind]
				a.model, a.effort = choice.Model, choice.Effort
			}
		}
	}
	a.codexSpeed = options.CodexSpeed
	a.dshMode = dshPermission(options.DSHMode).value
	a.dshTeam = options.DSHTeam
	a.claudeMode = "default"
	if options.ClaudeMode != "" {
		a.claudeMode = options.ClaudeMode
	}
}

type projectTerminal struct {
	terms []*termTab
	index int
	open  bool
}

func (a *App) stashProjectTerminal() {
	if a.projectTerminals == nil {
		a.projectTerminals = make(map[string]projectTerminal)
	}
	a.projectTerminals[projectKey(a.cwd)] = projectTerminal{terms: a.terms, index: a.termIndex, open: a.termOpen}
}

func (a *App) restoreProjectTerminal(path string) {
	saved, ok := a.projectTerminals[projectKey(path)]
	delete(a.projectTerminals, projectKey(path))
	a.terms, a.termIndex = saved.terms, saved.index
	if ok {
		a.termOpen = saved.open
	}
}

// openProject moves the window to another folder, bringing back that
// project's strip and leaving the one on screen in its place.
func (a *App) openProject(path string) { a.changeProject(path, nil) }

// A home callback keeps the new-task page in front of the restored tabs.
func (a *App) changeProject(path string, home func()) {
	path = projectKey(path)
	// Entering a folder is also how a removed project comes back — even the
	// one already on screen, whose strip is left alone below.
	delete(a.removed, path)
	if path == projectKey(a.cwd) {
		if home != nil {
			home()
		}
		return
	}
	// The strip is stashed and rebuilt from disk on the way back, so edits
	// that are not saved would be gone: ask about them before switching.
	// The switch repeats behind the answer, when the tabs read clean.
	if keys := a.dirtyFileKeys(); len(keys) > 0 {
		a.askSaveMany(keys, func() { a.changeProject(path, home) })
		return
	}
	a.stashTabs()
	a.stashProjectRuntime()
	a.stashProjectTerminal()
	a.cwd = path
	a.restoreProjectOptions(path)
	a.prepareProjectView(path)
	a.restoreProjectTerminal(path)
	a.cwdChosen = true
	activate := home == nil
	if _, cached := a.projectRuntime[path]; cached {
		activate = false
	}
	a.restoreProjectTabs(path, activate)
	if home != nil {
		home()
	}
	a.syncWorkspace()
	a.selPath = ""
	if view := a.projectTabs[path].View; view != nil {
		a.selPath = view.SelectedPath
	}
	a.restoreProjectRuntime(path, home == nil)
	if home == nil {
		a.restoreProjectSelection(path)
	}
	a.saveState()
	if a.panel == PanelSearch && a.findQuery != "" {
		a.runFind()
	}

}

// togglePin lifts a conversation to the top of its project, or lets it fall
// back into the list.
func (a *App) togglePin(id string) {
	if a.pinned[id] {
		delete(a.pinned, id)
		a.setNotice("已取消置顶")
	} else {
		a.pinned[id] = true
		a.setNotice("已置顶")
	}
	a.saveState()
}

// pinProject keeps a project at the top of the sidebar, in the order the
// pins were made.
func (a *App) pinProject(path string) {
	for _, p := range a.pinnedProjects {
		if p == path {
			return
		}
	}
	a.pinnedProjects = append(a.pinnedProjects, path)
	a.saveState()
}

// unpinProject drops a project's pin.
func (a *App) unpinProject(path string) {
	var kept []string
	for _, p := range a.pinnedProjects {
		if p != path {
			kept = append(kept, p)
		}
	}
	a.pinnedProjects = kept
}

func (a *App) projectPinned(path string) bool {
	for _, p := range a.pinnedProjects {
		if p == path {
			return true
		}
	}
	return false
}

// removeProject hides a folder from the sidebar. Its conversations stay
// with Codex and stay reachable under 最近.
func (a *App) removeProject(path string) {
	next := ""
	for _, g := range a.groups() {
		if g.path != path {
			next = g.path
			break
		}
	}
	a.removed[path] = true
	a.unpinProject(path)
	a.saveState()
	if projectKey(a.cwd) == path && next != "" {
		a.openProject(next)
	}
	a.setNotice("已移除项目 " + filepath.Base(path))
}

// archiveProject moves every conversation of a project to 最近's archive.
func (a *App) archiveProject(g projectGroup) {
	ids := append([]string(nil), g.items...)
	if len(ids) == 0 || a.cli == nil {
		return
	}
	owners := map[string]agentapi.Backend{}
	for _, id := range ids {
		owners[id] = a.backendForSession(a.sessions[id])
	}
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              "归档聊天",
			Message:            fmt.Sprintf("归档「%s」的 %d 个任务？", g.name, len(ids)),
			Detail:             "任务会收进「最近」，随时可以找回。",
			Buttons:            []string{"取消", "归档"},
			DefaultButton:      1,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var done []string
		for _, id := range ids {
			if cli := owners[id]; cli != nil && cli.ArchiveThread(ctx, id, true) == nil {
				done = append(done, id)
			}
		}
		a.update(func() {
			for _, id := range done {
				a.markArchived(id)
			}
			switch len(done) {
			case 0:
				a.setNotice("归档失败")
			case 1:
				a.setNotice("已归档 1 个任务")
			default:
				a.setNotice(fmt.Sprintf("已归档 %d 个任务", len(done)))
			}
		})
	}()
}

// deleteThread removes a conversation for good, after asking.
func (a *App) deleteThread(id, name string) {
	var cli agentapi.Backend
	if s := a.sessions[id]; s != nil {
		cli = a.backendForSession(s)
	}
	for _, info := range a.archived {
		if info.ID == id {
			cli = a.backendForSession(&Session{Info: info})
			break
		}
	}
	if cli == nil {
		return
	}
	action, detail := "永久删除", "对话和它的记录会从 "+cli.Label()+" 里删掉，不能恢复。"
	if cli.Kind() == agentapi.KindDeepSeek {
		action, detail = "移除本地记录", "只移除 Yaha Code 中的历史，DeepSeek Harness 仍保留原会话。"
	}
	if id == "" {
		return
	}
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Title:              action + "任务",
			Message:            action + "「" + name + "」？",
			Detail:             detail,
			Buttons:            []string{"取消", action},
			DefaultButton:      0,
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if err != nil || res.Button != 1 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if err := cli.DeleteThread(ctx, id); err != nil {
			a.update(func() { a.setNotice("删除失败：" + shortErr(err.Error())) })
			return
		}
		a.update(func() {
			a.forgetThread(id)
			a.setNotice("已" + action + "「" + name + "」")
		})
	}()
}

// forgetThread drops everything the window kept of a deleted conversation.
func (a *App) forgetThread(id string) {
	s := a.sessions[id]
	lost := s != nil && a.current == s
	a.closeThreadTab(s)
	a.dropFromOrder(id)
	delete(a.sessions, id)
	delete(a.pinned, id)
	var kept []codex.SessionInfo
	for _, info := range a.archived {
		if info.ID != id {
			kept = append(kept, info)
		}
	}
	a.archived = kept
	if lost {
		a.current = nil
		a.tabIndex = -1
		a.page = PageHome
		a.lastThread = ""
	}
	a.saveState()
}

// recentThreads are the conversations 最近 lists: every project's, newest
// first, with the archived ones only when asked for. A limit of zero keeps
// them all, so the row can count what it does not show.
func (a *App) recentThreads(limit int) []codex.SessionInfo {
	// The list is copied and sorted every frame the sidebar draws; its
	// buffer is the app's, reused. The result is only good until the next
	// call, which is all the sidebar asks of it.
	all := a.recentBuf[:0]
	for _, id := range a.order {
		if s := a.sessions[id]; s != nil && s.Info.ID != "" {
			all = append(all, s.Info)
		}
	}
	if a.recentArchived {
		all = append(all, a.archived...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].UpdatedAt.After(all[j].UpdatedAt)
	})
	a.recentBuf = all
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

// threadMenu is the conversations' right-click menu, shared by the project
// rows and 最近. The same items hang off the row's ⋯ button.
func (a *App) threadMenu(row ui.Element, id, name string, active, archived bool) {
	row.PopoverMenu(a.threadActions(id, name, active, archived))
}

// threadActions is what a conversation offers: pin it, rename it, copy its
// id, stop a running turn, archive it, delete it.
func (a *App) threadActions(id, name string, active, archived bool) func(*ui.Menu) {
	return func(m *ui.Menu) {
		pin := "置顶"
		if a.pinned[id] {
			pin = "取消置顶"
		}
		m.Item(pin).OnClick(a.live.threads.action(func() {
			a.togglePin(id)
		}))

		m.Item("重命名").OnClick(a.live.threads.action(func() {
			a.renaming = id
			a.renameDraft = name
		}))
		m.Item("复制任务 ID").OnClick(func() { a.copyToClipboard(id, "已复制任务 ID") })

		if active {
			m.Item("中断这一轮").OnClick(a.action(func() { a.interruptTurn(a.sessions[id]) }))
		}
		m.Separator()

		if archived {
			m.Item("移出归档").OnClick(a.action(func() {
				a.archiveThread(id, false)
			}))
		} else {
			m.Item("归档").OnClick(a.action(func() { a.archiveThread(id, true) }))
		}
		m.Separator()
		m.Item("永久删除").Danger().OnClick(a.action(func() {
			a.deleteThread(id, name)
		}))
	}
}
