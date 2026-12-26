package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/deepseek"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

type modelCandidate struct {
	model             deepseek.ProviderModel
	checked, existing bool
}
type modelPicker struct {
	rows            []modelCandidate
	loading, direct bool
	query, err      string
	limit           int
}

func (m *modelPicker) populate(models, current []deepseek.ProviderModel) {
	existing := make(map[string]bool)
	checked := make(map[string]bool)
	for _, v := range current {
		existing[v.ID] = true
	}
	for _, v := range m.rows {
		checked[v.model.ID] = v.checked
	}
	m.rows = nil
	seen := make(map[string]bool)
	for _, v := range models {
		if v.ID == "" || seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		m.rows = append(m.rows, modelCandidate{v, !existing[v.ID] && checked[v.ID], existing[v.ID]})
	}
	slices.SortStableFunc(m.rows, func(a, b modelCandidate) int {
		if a.existing != b.existing {
			if a.existing {
				return 1
			}
			return -1
		}
		return strings.Compare(a.model.ID, b.model.ID)
	})
}

func (a *App) discoverModels(d *providerDraft, direct bool) {
	if d.picker == nil {
		d.picker = &modelPicker{direct: direct, limit: 40}
	}
	picker := d.picker
	if picker.loading {
		return
	}
	picker.err = ""
	path := a.backends[dshKind].BinaryPath()
	if path == "" {
		picker.err = "无法连接 Harness"
		return
	}
	picker.loading = true
	p := d.p
	p.Models = nil
	request := deepseek.ProviderRequest{Action: "discover", Revision: a.providers.data.Revision, Provider: p}
	go func() {
		result, err := deepseek.Providers(context.Background(), path, request)
		a.update(func() {
			if a.settingsForm == nil || a.settingsForm.provider != d || d.picker != picker {
				return
			}
			picker.loading = false
			if err != nil {
				picker.err = err.Error()
				return
			}
			picker.populate(result.Models, d.p.Models)
		})
	}()
}

func (a *App) modelPickerPage(f *settingsForm) {
	d := f.provider
	m := d.picker
	var selected []deepseek.ProviderModel
	var filtered []*modelCandidate
	query := strings.ToLower(strings.TrimSpace(m.query))
	available, marked := 0, 0
	for i := range m.rows {
		v := &m.rows[i]
		if v.checked && !v.existing {
			selected = append(selected, v.model)
		}
		if !strings.Contains(strings.ToLower(v.model.ID+" "+v.model.Name), query) {
			continue
		}
		filtered = append(filtered, v)
		if !v.existing {
			available++
			if v.checked {
				marked++
			}
		}
	}
	settingsCard(kit.CPU, "添加模型 · "+providerName(d.p), func() {
		if f.busy {
			ui.Spinner().Style(s.Width(16), s.Height(16))
			return
		}
		kit.QuietButton("取消", a.action(func() {
			if m.direct {
				a.settingsForm = nil
			} else {
				d.picker = nil
				f.err = ""
			}
		}))
		text := "加入列表"
		if m.direct {
			text = "批量添加"
		}
		kit.PrimaryButton(fmt.Sprintf("%s (%d)", text, len(selected)), a.action(func() {
			if len(selected) == 0 {
				return
			}
			prev := d.p
			d.p.Models = append(selected, d.p.Models...)
			d.p.Inherited = false
			if m.direct {
				if err := a.submitProvider(f, "models"); err != nil {
					f.err = err.Error()
				}
				d.p = prev // submitProvider snapshots the request. Keep retries idempotent.
			} else {
				d.picker = nil
				d.editing = -1
				f.err = ""
			}
		})).Disabled(m.loading || len(selected) == 0)
	}, func() {
		if f.busy {
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			filter := a.inputSignal(&m.query)
			input := ui.TextInput(filter).OnChange(func() { m.query = filter.Peek(); a.refresh() })

			input.Placeholder("搜索模型名称或 ID").Label("搜索可用模型").Style(s.Height(32), s.Grow(1), s.FontSize(design.SizeMD))
			kit.IconButton(kit.Refresh, "重新获取", a.action(func() { a.discoverModels(d, m.direct) })).Label("重新获取").Disabled(m.loading)
			kit.SecondaryButton("手动添加", a.action(func() { d.picker = nil; f.err = ""; d.addModel() }))
		})
		if f.err != "" {
			settingsHint(f.err)
		}
		if m.err != "" {
			settingsHint(m.err)
		}

		if m.loading {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
				settingsHint("正在获取模型列表…")
			})
			return
		}
		if len(m.rows) == 0 {
			if m.err == "" {
				settingsHint("提供商未返回可用模型，可手动添加。")
			}
			return
		}
		if len(filtered) == 0 {
			settingsHint("没有匹配的模型")
			return
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			all := available > 0 && available == marked
			label := "全选"
			if query != "" {
				label = "全选搜索结果"
			}
			if all {
				label = "取消" + label
			}
			kit.QuietButton(label, a.action(func() {
				for _, v := range filtered {
					if !v.existing {
						v.checked = !all
					}
				}
			})).Disabled(available == 0)
			settingsHint(fmt.Sprintf("%d 个可添加", available))
			ui.Spacer().Style(s.Grow(1))
			if len(selected) > 0 {
				kit.QuietButton("清空选择", a.action(func() {
					for i := range m.rows {
						m.rows[i].checked = false
					}
				}))
			}
		})
		kit.Hairline()
		ui.Column().Style(s.Gap(3)).Children(func() {
			for _, v := range filtered[:min(m.limit, len(filtered))] {
				id := v.model.ID
				ui.Row().Key(id).Style(s.Gap(8), s.Height(32), s.Align(s.Center)).Children(func() {
					checked := ui.NewSignal(v.checked)
					ui.Checkbox(checked, id).OnChange(func() { v.checked = checked.Peek(); a.refresh() }).Label(id).Disabled(v.existing).Style(s.MaxWidth(380))
					if v.model.Name != "" {
						ui.Text(v.model.Name).Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
					}
					ui.Spacer().Style(s.Grow(1))
					if v.existing {
						kit.Tag("已添加", design.Ink2, design.Field)
					}
				})
			}
		})
		if m.limit < len(filtered) {
			kit.QuietButton("显示更多", a.action(func() { m.limit += 40 }))
		}
	})
}
