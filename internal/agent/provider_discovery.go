package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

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

func (a *App) modelPickerPage(c *ui.Context, f *settingsForm) {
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
	settingsCard(c, kit.CPU, "添加模型 · "+providerName(d.p), func() {
		if f.busy {
			ui.Spinner(c).Size(16, 16)
			return
		}
		kit.QuietButton(c, "取消", func() {
			if m.direct {
				a.settingsForm = nil
			} else {
				d.picker = nil
				f.err = ""
			}
		})
		text := "加入列表"
		if m.direct {
			text = "批量添加"
		}
		kit.PrimaryButton(c, fmt.Sprintf("%s (%d)", text, len(selected)), func() {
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
		}).Disabled(m.loading || len(selected) == 0)
	}, func() {
		if f.busy {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &m.query).Label("搜索可用模型").Placeholder("搜索模型名称或 ID").Height(32).Grow(1).FontSize(design.SizeMD)
			kit.IconButton(c, kit.Refresh, "重新获取", func() { a.discoverModels(d, m.direct) }).Label("重新获取").Disabled(m.loading)
			kit.SecondaryButton(c, "手动添加", func() { d.picker = nil; f.err = ""; d.addModel() })
		})
		if f.err != "" {
			settingsHint(c, f.err)
		}
		if m.err != "" {
			settingsHint(c, m.err)
		}
		if m.loading {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() { ui.Spinner(c).Size(16, 16); settingsHint(c, "正在获取模型列表…") })
			return
		}
		if len(m.rows) == 0 {
			if m.err == "" {
				settingsHint(c, "提供商未返回可用模型，可手动添加。")
			}
			return
		}
		if len(filtered) == 0 {
			settingsHint(c, "没有匹配的模型")
			return
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			all := available > 0 && available == marked
			label := "全选"
			if query != "" {
				label = "全选搜索结果"
			}
			if all {
				label = "取消" + label
			}
			kit.QuietButton(c, label, func() {
				for _, v := range filtered {
					if !v.existing {
						v.checked = !all
					}
				}
			}).Disabled(available == 0)
			settingsHint(c, fmt.Sprintf("%d 个可添加", available))
			ui.Spacer(c).Grow(1)
			if len(selected) > 0 {
				kit.QuietButton(c, "清空选择", func() {
					for i := range m.rows {
						m.rows[i].checked = false
					}
				})
			}
		})
		kit.Hairline(c)
		ui.Column(c).Gap(3).Children(func() {
			for _, v := range filtered[:min(m.limit, len(filtered))] {
				id := v.model.ID
				ui.Row(c).Key(id).Gap(8).Height(32).AlignItems(ui.Center).Children(func() {
					ui.Checkbox(c, &v.checked, id).Label(id).Disabled(v.existing).MaxWidth(380)
					if v.model.Name != "" {
						ui.Text(c, v.model.Name).FontSize(design.SizeSM).TextColor(design.Ink2).Grow(1).SingleLine().Ellipsis("…")
					}
					ui.Spacer(c).Grow(1)
					if v.existing {
						kit.Tag(c, "已添加", design.Ink2, design.Field)
					}
				})
			}
		})
		if m.limit < len(filtered) {
			kit.QuietButton(c, "显示更多", func() { m.limit += 40 })
		}
	})
}
