package agent

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"my-codex/internal/codex"
	"my-codex/internal/workspace"
)

func ignoreWorkspacePath(path string, isDir bool) bool {
	if !isDir {
		return false
	}
	path = filepath.ToSlash(path)
	if strings.HasPrefix(path, ".git/objects") || strings.HasPrefix(path, ".git/logs") {
		return true
	}
	for _, part := range strings.Split(path, "/") {
		switch part {
		case "node_modules", ".mygo", ".venv", "__pycache__":
			return true
		}
	}
	return false
}

func (a *App) ensureWorkspaceWatch(root string) {
	if a.win == nil || root == a.watchRoot {
		return
	}
	if a.watchCancel != nil {
		a.watchCancel()
	}
	a.watchRoot = root
	if root == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	a.watchContext = ctx
	a.fetchScheduled = false
	go func() {
		// Linked worktrees keep their Git metadata outside the visible project.
		cmd := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
		metadata, _ := cmd.Output()
		paths := map[string]bool{root: false}
		for _, path := range strings.Split(strings.TrimSpace(string(metadata)), "\n") {
			if filepath.IsAbs(path) && path != root && !strings.HasPrefix(path, root+string(filepath.Separator)) {
				paths[path] = true
			}
		}
		for path := range paths {
			for parent := range paths {
				if path != parent && strings.HasPrefix(path, parent+string(filepath.Separator)) {
					delete(paths, path)
					break
				}
			}
		}
		for path, gitOnly := range paths {
			go a.watchWorkspacePath(ctx, root, path, gitOnly)
		}
	}()
}

func (a *App) watchWorkspacePath(ctx context.Context, root, path string, gitOnly bool) {
	watcher, err := mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{
		Recursive: true, HintsOnly: true, Debounce: 250 * time.Millisecond, MaxDelay: time.Second,
		Ignore: func(path string, isDir bool) bool {
			if gitOnly {
				path = ".git/" + path
			}
			return ignoreWorkspacePath(path, isDir)
		},
	})
	if err == nil {
		defer watcher.Close()
		for {
			events, nextErr := watcher.Next(ctx)
			if nextErr != nil {
				err = nextErr
				break
			}
			if gitOnly {
				events = []mygo.FileEvent{{Op: mygo.FileHint, Path: ".git", IsDir: true}}
			}
			a.post(func() {
				if ctx.Err() == nil && a.workdir() == root {
					a.applyWorkspaceHints(events)
				}
			})
		}
	}
	if ctx.Err() == nil && !errors.Is(err, io.EOF) {
		a.update(func() {
			if a.workdir() == root {
				a.setNotice("文件监听失败：" + shortErr(err.Error()))
			}
		})
	}
}

// Local filesystem events cannot report changes on the server. Fetch only
// the configured upstream remote and leave the index and worktree alone.
func (a *App) checkUpstream() {
	ctx, st := a.watchContext, a.git
	if ctx == nil || ctx.Err() != nil || a.panel != PanelGit || a.gitWorkdir != a.workdir() ||
		!st.Repo || st.Upstream == "" || a.gitRemoteBusy || a.fetchScheduled {
		return
	}
	a.fetchScheduled = true
	time.AfterFunc(time.Minute, func() {
		if ctx.Err() == nil {
			a.post(func() {
				if ctx.Err() == nil {
					a.fetchScheduled = false
					a.checkUpstream()
				}
			})
		}
	})
	go func() {
		timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		err := workspace.FetchUpstream(timeout, st.Root)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				a.refreshGit()
			}
		})
	}()
}

func (a *App) refreshAgentChanges(cwd string, it *codex.Item) {
	if it.CWD != "" {
		cwd = it.CWD
	}
	root := a.workdir()
	if !filepath.IsAbs(root) || !inside(root, cwd) {
		return
	}
	if it.Kind == codex.KindCommand {
		// Commands have no path list. The watcher reports writes and the
		// end of the turn reconciles any missed filesystem notifications.
		a.refreshGit()
		return
	}
	var events []mygo.FileEvent
	for _, change := range it.Changes {
		path := change.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		if rel, err := filepath.Rel(root, path); err == nil && inside(root, path) {
			events = append(events, mygo.FileEvent{Op: mygo.FileHint, Path: rel})
		}
	}
	if len(events) == 0 {
		events = []mygo.FileEvent{{Op: mygo.FileHint, Path: ".", IsDir: true}}
	}
	a.applyWorkspaceHints(events)
}

func (a *App) refreshWorkspaceFiles() {
	for dir := range a.tree {
		a.reloadDir(dir)
	}
	for dir := range a.treeBusy {
		if _, ok := a.tree[dir]; !ok {
			a.reloadDir(dir)
		}
	}
	for i := range a.tabs {
		if t := &a.tabs[i]; t.Kind == TabFile && inside(a.workdir(), t.Path) {
			a.loadFile(t)
		}
	}
}

// Hints name directories, so reread only matching cached folders, never the full tree.
func (a *App) applyWorkspaceHints(events []mygo.FileEvent) {
	root := a.workdir()
	dirs := map[string]bool{}
	files := map[int]bool{}
	fullGit, contentChanged := false, false
	for _, event := range events {
		relative := filepath.ToSlash(filepath.Clean(event.Path))
		// A root hint can absorb hints from .git in the same batch.
		if relative == "." {
			fullGit = true
		}
		if relative == ".git" || strings.HasPrefix(relative, ".git/") {
			fullGit = true
			continue
		}
		contentChanged = true
		changed := filepath.Join(root, relative)
		for i := range a.tabs {
			if t := &a.tabs[i]; t.Kind == TabFile && inside(changed, t.Path) {
				files[i] = true
			}
		}
		for dir := range a.treeBusy {
			if dir == filepath.Dir(changed) || inside(changed, dir) {
				dirs[dir] = true
			}
		}
		if _, loaded := a.tree[filepath.Dir(changed)]; loaded {
			dirs[filepath.Dir(changed)] = true
		}
		for dir := range a.tree {
			if dir == changed || strings.HasPrefix(dir, changed+string(filepath.Separator)) {
				dirs[dir] = true
			}
		}
		if changed == filepath.Join(root, ".codex") || relative == "." {
			a.hookReview = nil
			a.live.hooks.refresh()
		}
	}
	if contentChanged {
		a.queueFindRefresh()
	}
	for i := range files {
		a.loadFile(&a.tabs[i])
	}
	for dir := range dirs {
		a.reloadDir(dir)
	}
	a.readGit(fullGit)
}
