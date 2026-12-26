package agent

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A form replaces its list, so a long catalog cannot put the editor below
// the fold. Leaving a section discards its uncommitted fields.
type settingsForm struct {
	provider                            *providerDraft
	original, name, target, detail, err string
	custom, global, remove, busy        bool
	expected                            []byte
}

func (a *App) settingsSelect(label string, value *string, options []string, change func(string)) {
	ui.Column().Key(label).Style(s.Gap(6)).Children(func() {
		settingsHint(label)
		selected := ui.NewSignal(*value)
		ui.Select(selected, options).Label("选择"+label).Style(s.Height(34), s.Width(s.Fill), s.FontSize(design.SizeMD)).OnChange(func() { *value = selected.Peek(); change(*value); a.refresh() })
	})
}

func (a *App) settingsInput(label, hint string, value *string) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
		ui.TextInput(a.inputSignal(value)).Placeholder(hint).Label("输入"+label).Style(s.Width(s.Fill), s.Height(34), s.FontSize(design.SizeMD))
	})
}

func (a *App) settingsArea(label, hint string, value *string, lines int) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
		ui.TextAreaBase(a.inputSignal(value)).Placeholder(hint).Lines(lines, 12).Label("输入"+label).Style(s.Width(s.Fill), s.Font(design.Mono), s.FontSize(design.SizeSM), s.TextColor(design.Ink), s.Padding(10), s.Background(design.Inset), s.Radius(design.RadiusControl), s.BorderWidth(1), s.BorderColor(design.LineStrong))
	})
}

func settingsHint(text string) {
	ui.Text(text).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
}

func (a *App) settingsFormCard(icon *ui.SVG, title string, f *settingsForm, fields func(), save func() error) {
	settingsCard(icon, title, func() {
		if f.busy {
			ui.Spinner().Style(s.Width(16), s.Height(16))
			return
		}
		kit.QuietButton("取消", a.action(func() { a.settingsForm = nil }))
		label := "保存"
		if f.remove {
			label = "确认删除"
		}
		kit.PrimaryButton(label, a.action(func() {
			if err := save(); err != nil {
				f.err = err.Error()
				return
			}
			if !f.busy {
				a.settingsForm = nil
			}
			a.settingsQuery = ""
		}))
	}, func() {
		if f.err != "" {
			ui.Text(f.err).Style(s.FontSize(design.SizeSM), s.TextColor(design.RedInk)).Selectable()
		}
		if !f.busy {
			fields()
		}
	})
}

func (a *App) searchSettings(count int, hint string, rows func()) {
	query := a.inputSignal(&a.settingsQuery)

	if count > 5 || a.settingsQuery != "" {
		ui.TextInput(query).Placeholder(hint).Label(hint).Style(s.Width(s.Fill), s.Height(32), s.FontSize(design.SizeMD))
	}
	ui.Dynamic(func() { a.settingsQuery = query.Get(); rows() })
}
func (a *App) matchesSettings(text string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(a.settingsQuery)))
}

func (a *App) applyPreferences(kind agentapi.Kind) {
	if client, ok := a.backends[kind].(agentapi.Configurable); ok {
		client.SetPreferences(a.preferences[kind])
	}
}

// Keep the engine's raw catalog intact so a hidden row can be restored
// and a renamed row keeps the provider's advertised capabilities.
func (a *App) visibleModels(kind agentapi.Kind, raw []codex.Model) []codex.Model {
	if kind == dshKind {
		return a.providers.models(raw)
	}
	entries := a.preferences[kind].Models
	if len(entries) == 0 {
		return raw
	}
	models := slices.Clone(raw)
	for _, entry := range entries {
		index := slices.IndexFunc(models, func(m codex.Model) bool { return m.Model == entry.ID })
		switch {
		case entry.Hidden && index >= 0:
			models = slices.Delete(models, index, index+1)
		case !entry.Hidden && index >= 0 && entry.Label != "":
			models[index].DisplayName = entry.Label
		case !entry.Hidden && index < 0 && entry.Custom:
			models = append(models, codex.Model{ID: entry.ID, Model: entry.ID, DisplayName: entry.Label})
		}
	}
	return models
}

// ACP model IDs are JSON-encoded [provider, model] pairs in DSH.
func modelID(kind agentapi.Kind, text string) (string, error) {
	id := strings.TrimSpace(text)
	if id == "" || strings.HasPrefix(id, "-") || strings.ContainsAny(id, "\r\n\x00") {
		return "", errors.New("请输入有效的模型 ID")
	}
	if kind == agentapi.KindDeepSeek {
		provider, model, ok := strings.Cut(id, "/")
		if !ok || provider == "" || model == "" {
			return "", errors.New("请按 provider/model 格式填写")
		}
		data, _ := json.Marshal([]string{provider, model})
		id = string(data)
	}
	return id, nil
}

func displayModelID(kind agentapi.Kind, id string) string {
	var parts []string
	if kind == agentapi.KindDeepSeek && json.Unmarshal([]byte(id), &parts) == nil && len(parts) == 2 {
		return strings.Join(parts, "/")
	}
	return id
}

// Catalog entries are shared across projects. A renamed or deleted custom ID
// must not be sent by a different project after its next restore. Copy before
// editing because the asynchronous state writer may still own those snapshots.
func (a *App) replaceSavedModel(kind agentapi.Kind, old, next string) {
	if old == "" || old == next {
		return
	}
	for root, tabs := range a.projectTabs {
		if tabs.Options == nil {
			continue
		}
		opts := *tabs.Options
		switch {
		case opts.Agent == string(kind) && opts.Model == old:
			opts.Model = next
		case opts.EngineChoices[kind].Model == old:
			choice := opts.EngineChoices[kind]
			choice.Model = next
			opts.EngineChoices = maps.Clone(opts.EngineChoices)
			opts.EngineChoices[kind] = choice
		default:
			continue
		}
		tabs.Options = &opts
		a.projectTabs[root] = tabs
	}
}

func (a *App) updateModel(kind agentapi.Kind, raw []codex.Model, original string, entry agentapi.ModelEntry, remove bool) error {
	prefs := a.preferences[kind]
	entries := slices.Clone(prefs.Models)
	if !remove && entry.Custom && original != entry.ID {
		if slices.ContainsFunc(raw, func(m codex.Model) bool { return m.Model == entry.ID }) || slices.ContainsFunc(entries, func(m agentapi.ModelEntry) bool { return m.ID == entry.ID }) {
			return errors.New("该模型 ID 已存在")
		}
	}
	entries = slices.DeleteFunc(entries, func(m agentapi.ModelEntry) bool { return m.ID == original })
	if !remove {
		entries = append(entries, entry)
	}
	prefs.Models = entries
	a.preferences[kind] = prefs
	a.applyPreferences(kind)
	choice := a.choiceFor(kind)
	models := a.visibleModels(kind, raw)
	next := entry.ID
	if remove && entry.Custom || entry.Hidden {
		next = engineChoice{}.normalized(kind, models, codex.Config{}).Model
	}
	a.replaceSavedModel(kind, original, next)
	if original != "" && choice.Model == original {
		choice.Model = next
		a.setChoice(kind, models, choice)
	} else {
		a.saveState()
	}
	return nil
}

func (a *App) modelSettings(kind agentapi.Kind, info engineInfo) {
	raw := info.models
	if f := a.settingsForm; f != nil {
		title := "添加模型"
		if f.original != "" {
			title = "编辑模型"
		}
		if f.remove {
			title = "删除模型"
		}
		a.settingsFormCard(kit.CPU, title, f, func() {
			if f.remove {
				settingsHint("从 Yaha Code 的模型列表删除「" + f.name + "」？")
			} else {
				a.settingsInput("显示名称", "模型在列表中的名字", &f.name)
				if f.custom {
					a.settingsInput("模型 ID", "服务支持的模型 ID", &f.target)
					settingsHint("仅添加到此 Agent 的模型列表。请使用已配置服务支持的 ID。")
				} else {
					settingsHint("内置模型 · " + displayModelID(kind, f.original))
				}
			}
		}, func() error {
			entry := agentapi.ModelEntry{ID: f.original, Label: strings.TrimSpace(f.name), Custom: f.custom}
			if f.custom && !f.remove {
				id, err := modelID(kind, f.target)
				if err != nil {
					return err
				}
				entry.ID = id
				if entry.Label == "" {
					entry.Label = strings.TrimSpace(f.target)
				}
			}
			return a.updateModel(kind, raw, f.original, entry, f.remove || (!entry.Custom && entry.Label == ""))
		})
		return
	}
	models := a.visibleModels(kind, raw)
	choice := a.choiceFor(kind)
	if kind != a.agent {
		choice = choice.normalized(kind, models, info.cfg)
	}
	settingsCard(kit.CPU, "模型", func() {
		kit.SecondaryButton("添加模型", a.action(func() { a.settingsForm = &settingsForm{custom: true} }))
	}, func() {
		if options, selected := choice.efforts(kind, models); len(options) > 1 && len(models) > 0 {
			ui.Row().Style(s.Gap(10), s.Padding(0, 9, 0, 9), s.Align(s.Center)).Children(func() {
				ui.Text("推理强度").Style(s.FontSize(design.SizeMD), s.TextColor(design.Ink), s.Grow(1))
				effort := ui.NewSignal(engineEffortLabel(kind, selected))
				a.effortSlider(kind, models, choice, effort)
				ui.Text(effort).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2))
			})
			kit.Hairline()
		}
		a.searchSettings(len(models), "搜索模型", func() {
			hidden := false
			for _, entry := range a.preferences[kind].Models {
				hidden = hidden || entry.Hidden
			}
			shown := 0
			ui.Column().Style(s.Gap(4)).Children(func() {
				for _, model := range models {
					label := model.DisplayName
					if label == "" {
						label = model.Model
					}
					if !a.matchesSettings(label + " " + model.Model) {
						continue
					}
					shown++
					custom := slices.ContainsFunc(a.preferences[kind].Models, func(e agentapi.ModelEntry) bool { return e.ID == model.Model && e.Custom })
					ui.Row().Key(model.Model).Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1)).Children(func() {
							a.settingsRadio(label, "", choice.Model == model.Model, func() {
								a.setChoice(kind, models, engineChoice{Model: model.Model, Effort: choice.Effort})
							})
						})
						if model.Model == "" {
							return
						}
						if custom {
							kit.Tag("自定义", design.Ink2, design.Field)
						}
						kit.QuietButton("编辑", a.action(func() {
							a.settingsForm = &settingsForm{original: model.Model, name: label, target: displayModelID(kind, model.Model), custom: custom}
						})).Label("编辑模型 " + label)
						if custom {
							kit.IconButton(kit.Trash, "删除模型", a.action(func() { a.settingsForm = &settingsForm{original: model.Model, name: label, custom: true, remove: true} })).Label("删除模型 " + label)
						} else {
							kit.QuietButton("隐藏", a.action(func() {
								_ = a.updateModel(kind, raw, model.Model, agentapi.ModelEntry{ID: model.Model, Label: label, Hidden: true}, false)
							})).Label("隐藏模型 " + label)
						}
					})
				}
			})
			if shown == 0 {
				settingsHint("暂无匹配的模型")
			}
			if hidden {
				kit.QuietButton("恢复隐藏的模型", a.action(func() {
					prefs := a.preferences[kind]
					prefs.Models = slices.Clone(prefs.Models)
					for i := range prefs.Models {
						prefs.Models[i].Hidden = false
					}
					a.preferences[kind] = prefs
					a.saveState()
				}))
			}
		})
	})
}
