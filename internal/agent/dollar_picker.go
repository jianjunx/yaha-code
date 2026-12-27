package agent

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/kit"
)

type dollarPicker struct {
	root, thread        string
	open                bool
	generation, loading int
	failed              bool
	loaded              time.Time
	items, chosen       []codex.UserPart
	// note explains why there is nothing to show, when that is not a failure.
	note string
}

func (d *dollarPicker) status() string {
	if d.loading > 0 {
		return "正在加载…"
	}
	if d.note != "" {
		return d.note
	}
	if d.failed {
		return "部分候选未能加载，重新输入 $ 可重试"
	}
	return "无匹配项"
}

func (a *App) updateDollarPicker() {
	d := &a.dollars
	_, _, active := prefixedToken(a.composerPrefix(), "$")
	if !active {
		d.open = false
		return
	}
	a.pickerOpen = true
	if !d.open {
		a.ensureDollarCatalog()
	}
	d.open = true
}

func (a *App) ensureDollarCatalog() {
	d := &a.dollars
	if a.agent == agentapi.KindDeepSeek {
		*d = dollarPicker{generation: d.generation + 1, note: "DeepSeek ACP 未提供技能列表"}
		return
	}
	root, thread := a.workdir(), ""
	if a.current != nil {
		thread = a.current.Info.ID
	}
	if d.root != root || d.thread != thread {
		previous := *d
		*d = dollarPicker{generation: previous.generation + 1, root: root, thread: thread}
		if previous.root == root {
			d.chosen = previous.chosen
			for _, item := range previous.items {
				if !strings.HasPrefix(item.Path, "app://") {
					d.items = append(d.items, item)
				}
			}
		}
	}
	if d.loading > 0 || (!d.failed && time.Since(d.loaded) < time.Minute) {
		return
	}
	cli := a.codexClient()
	if cli == nil {
		// Claude Code answers none of the Codex catalog calls; it announces
		// its commands and skills when a conversation starts, and those are
		// the candidates here. Before that first message there is a CLI but
		// nothing said yet, which is not a failure.
		if catalog, ok := a.catalogFor(thread); ok && len(catalogItems(catalog)) > 0 {
			d.items = catalogItems(catalog)
			d.loaded = time.Now()
			return
		}
		if a.claudeSession() {
			d.note = "Claude Code 还没启动：先发一条消息，它的技能和命令就会出现在这里"
			return
		}
		d.failed = true
		return
	}
	d.generation++
	generation := d.generation
	d.failed, d.loading = false, 3
	for _, method := range []string{"skills/list", "plugin/installed", "app/list"} {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			items, err := dollarCatalog(ctx, cli, method, root, thread)
			a.post(func() {
				if d.generation != generation {
					return
				}
				d.loading--
				d.failed = d.failed || err != nil
				if err == nil || len(items) > 0 {
					d.items = slices.DeleteFunc(d.items, func(item codex.UserPart) bool {
						switch method {
						case "skills/list":
							return item.Type == "skill"
						case "plugin/installed":
							return strings.HasPrefix(item.Path, "plugin://")
						default:
							return strings.HasPrefix(item.Path, "app://")
						}
					})
				}
				d.items = append(d.items, items...)
				a.live.suggestions.refresh()
				a.live.transcript.refresh()
				if d.loading == 0 {
					d.loaded = time.Now()
				}
			})
		}()
	}
}

func dollarCatalog(ctx context.Context, cli *codex.Client, method, root, thread string) ([]codex.UserPart, error) {
	params := map[string]any{"cwds": []string{root}}
	var items []codex.UserPart
	add := func(kind, name, path string) {
		if name != "" && path != "" {
			items = append(items, codex.UserPart{Type: kind, Name: name, Path: path})
		}
	}
	switch method {
	case "skills/list":
		var res struct {
			Data []struct {
				Skills []struct {
					Name, Path string
					Enabled    bool
				}
			}
		}
		if err := cli.Call(ctx, method, params, &res); err != nil {
			return nil, err
		}
		for _, group := range res.Data {
			for _, s := range group.Skills {
				if s.Enabled {
					add("skill", s.Name, s.Path)
				}
			}
		}
	case "plugin/installed":
		var res struct {
			Marketplaces []struct {
				Plugins []struct {
					Name, ID           string
					Installed, Enabled bool
				}
			}
		}
		if err := cli.Call(ctx, method, params, &res); err != nil {
			return nil, err
		}
		for _, group := range res.Marketplaces {
			for _, p := range group.Plugins {
				if p.Installed && p.Enabled && p.ID != "" {
					add("mention", p.Name, "plugin://"+p.ID)
				}
			}
		}
	case "app/list":
		params = map[string]any{"forceRefetch": false}
		if thread != "" {
			params["threadId"] = thread
		}
		for {
			var res struct {
				Data []struct {
					Name, ID                string
					IsEnabled, IsAccessible bool
				}
				NextCursor string
			}
			if err := cli.Call(ctx, method, params, &res); err != nil {
				return items, err
			}
			for _, app := range res.Data {
				if app.IsEnabled && app.IsAccessible && app.ID != "" {
					add("mention", app.Name, "app://"+app.ID)
				}
			}
			if res.NextCursor == "" || params["cursor"] == res.NextCursor {
				break
			}
			params["cursor"] = res.NextCursor
		}
	}
	return items, nil
}

func (a *App) dollarOptions(query string) []composerOption {
	d := &a.dollars
	if d.root != a.workdir() {
		return nil
	}
	var options []composerOption
	query = strings.ToLower(query)
	for _, item := range d.items {
		if !strings.Contains(strings.ToLower(item.Name), query) {
			continue
		}
		label := "$" + item.Name
		if strings.HasPrefix(item.Path, "claude://") {
			// Claude Code takes these by name, so they go into the draft as
			// the command itself rather than as a file reference.
			detail := "Claude 命令"
			if item.Type == "skill" {
				detail = "Claude 技能"
			}
			options = append(options, composerOption{label: label, detail: detail, icon: kit.Wrench, choose: func() {
				a.selectComposerToken("$")
				a.insertComposer("/" + item.Name)
				d.open = false
			}})
			continue
		}
		detail := "技能"
		if strings.HasPrefix(item.Path, "plugin://") {
			detail = "插件"
		} else if strings.HasPrefix(item.Path, "app://") {
			detail = "应用"
		}
		options = append(options, composerOption{label: label, detail: detail, icon: kit.Wrench, choose: func() {
			a.selectComposerToken("$")
			a.insertComposer(skillChipText(item))
			d.open = false
		}})
	}
	return options
}

// Older project drafts kept the chosen skill separately from its $name.
func (a *App) restoreComposerSkills() {
	for _, ref := range a.dollars.chosen {
		token := "$" + ref.Name
		if ref.Name == "" || ref.Path == "" {
			continue
		}
		var out strings.Builder
		rest := a.draft
		for {
			before, after, found := strings.Cut(rest, token)
			if !found {
				break
			}
			prev, _ := utf8.DecodeLastRuneInString(before)
			next, _ := utf8.DecodeRuneInString(after)
			out.WriteString(before)
			if (before == "" || unicode.IsSpace(prev)) && (after == "" || !(unicode.IsLetter(next) || unicode.IsDigit(next) || strings.ContainsRune("_-", next))) {
				out.WriteString(skillChipText(ref))
			} else {
				out.WriteString(token)
			}
			rest = after
		}
		out.WriteString(rest)
		a.draft = out.String()
	}
	a.dollars.chosen = nil
}
