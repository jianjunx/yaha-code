package agent

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"my-codex/internal/workspace"
)

type mentionIndex struct {
	root       string
	files      []string
	loaded     time.Time
	busy       bool
	cancel     context.CancelFunc
	err        error
	generation uint64
}

func (state *mentionIndex) invalidate() {
	if state.cancel != nil {
		state.cancel()
	}
	state.generation++
	state.busy, state.loaded = false, time.Time{}
}

func (a *App) ensureMentionIndex() {
	state, root := &a.mentionIndex, a.workdir()
	if state.root != root {
		if state.cancel != nil {
			state.cancel()
		}
		*state = mentionIndex{root: root, generation: state.generation + 1}
	}
	if a.win == nil || root == "" || state.busy || time.Since(state.loaded) < 2*time.Second {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	state.cancel, state.busy = cancel, true
	generation := state.generation
	go func() {
		defer cancel()
		files, err := workspace.FilePaths(ctx, root)
		a.post(func() {
			if state.generation != generation || state.root != root {
				return
			}
			state.files, state.err, state.loaded, state.busy = files, err, time.Now(), false
			a.applyMentionResults()
			a.live.suggestions.refresh()
		})
	}()
}

func (a *App) searchMention() {
	_, query, active := mentionToken(a.composerPrefix())
	a.mentionRoot, a.mentionQuery, a.mentionFiles = a.workdir(), query, nil
	a.mentionBusy = false
	if !active {
		return
	}
	a.pickerOpen = true
	a.ensureMentionIndex()
	a.applyMentionResults()
}

func (a *App) applyMentionResults() {
	_, query, active := mentionToken(a.composerPrefix())
	root := a.workdir()
	if !active || a.mentionIndex.root != root {
		return
	}
	a.mentionRoot, a.mentionQuery = root, query
	a.mentionBusy = a.mentionIndex.busy
	if filepath.IsAbs(query) {
		if relative, err := filepath.Rel(root, query); err == nil {
			query = relative
		}
	}
	a.mentionFiles = mentionMatches(a.mentionIndex.files, query)
}

func mentionMatches(files []string, query string) []string {
	query = strings.ToLower(strings.TrimPrefix(filepath.ToSlash(query), "./"))
	type match struct {
		path string
		rank int
	}
	matches := make([]match, 0)
	for _, file := range files {
		path := strings.ToLower(filepath.ToSlash(file))
		base := filepath.Base(path)
		rank := 0
		switch {
		case query == "":
			rank = strings.Count(path, "/")
		case path == query || base == query:
		case strings.HasPrefix(base, query):
			rank = 1
		case strings.Contains(base, query):
			rank = 2
		case strings.Contains(path, query):
			rank = 3
		default:
			rest := path
			for _, ch := range query {
				at := strings.IndexRune(rest, ch)
				if at < 0 {
					rank = -1
					break
				}
				rest = rest[at+len(string(ch)):]
			}
			if rank < 0 {
				continue
			}
			rank = 4
		}
		matches = append(matches, match{file, rank})
	}
	slices.SortFunc(matches, func(a, b match) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if len(a.path) != len(b.path) {
			return len(a.path) - len(b.path)
		}
		return strings.Compare(a.path, b.path)
	})
	results := make([]string, 0, min(30, len(matches)))
	for _, match := range matches[:min(30, len(matches))] {
		results = append(results, match.path)
	}
	return results
}
