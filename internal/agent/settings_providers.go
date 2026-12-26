package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/deepseek"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

const dshKind = agentapi.KindDeepSeek
const officialDSH = "deepseek-official"

type providerSettings struct {
	data          deepseek.ProviderResult
	busy          bool
	err, expanded string
	removed       map[string]bool
}
type providerDraft struct {
	providerType, protocol   string
	picker                   *modelPicker
	p                        deepseek.Provider
	key, message             string
	advanced, models, preset bool
	editing                  int
}

func (a *App) loadProviders() {
	b := a.backends[dshKind]
	if b == nil || b.BinaryPath() == "" || a.providers.busy {
		return
	}
	path := b.BinaryPath()
	a.providers.busy = true
	go func() {
		result, err := deepseek.Providers(context.Background(), path, deepseek.ProviderRequest{Action: "list"})
		a.update(func() {
			s := &a.providers
			s.busy = false
			if a.backends[dshKind] != b {
				a.loadProviders()
				return
			}
			if err != nil {
				s.err = err.Error()
				return
			}
			s.err = ""
			slices.SortStableFunc(result.Providers, func(a, b deepseek.Provider) int {
				if a.ID == officialDSH {
					return -1
				}
				if b.ID == officialDSH {
					return 1
				}
				return strings.Compare(a.ID, b.ID)
			})
			if s.removed == nil {
				s.removed = map[string]bool{}
			}
			for _, old := range s.data.Providers {
				s.removed[old.ID] = true
			}
			for _, p := range result.Providers {
				delete(s.removed, p.ID)
			}
			s.data = result
			choice := a.choiceFor(dshKind)
			var raw []codex.Model
			if a.agent == dshKind {
				raw = a.models
			}
			models := a.visibleModels(dshKind, raw)
			next := choice.dshDefault(models)
			if s.obsolete(choice.Model) {
				if len(models) == 0 {
					next = engineChoice{}
				}
				a.replaceSavedModel(dshKind, choice.Model, "")
			}
			if next != choice {
				a.setChoice(dshKind, models, next)
			}
		})
	}()
}

func providerName(p deepseek.Provider) string {
	if p.ID == officialDSH {
		return "DeepSeek 官方"
	}
	if p.Name != "" {
		return p.Name
	}
	return p.ID
}
func dshID(provider, id string) string {
	b, _ := json.Marshal([]string{provider, id})
	return string(b)
}
func splitDSH(id string) (string, string) {
	var pair []string
	if json.Unmarshal([]byte(id), &pair) == nil && len(pair) == 2 {
		return pair[0], pair[1]
	}
	return "", id
}
func (s *providerSettings) obsolete(id string) bool {
	provider, model := splitDSH(id)
	if s.removed[provider] {
		return true
	}
	for _, p := range s.data.Providers {
		if p.ID == provider && !p.Inherited {
			return !slices.ContainsFunc(p.Models, func(m deepseek.ProviderModel) bool { return m.ID == model })
		}
	}
	return false
}

// Merge configured models before the first ACP session. Retain the session's
// actual reasoning options, including those from account-only providers.
func (s *providerSettings) models(raw []codex.Model) []codex.Model {
	if len(s.data.Providers) == 0 {
		return raw
	}
	models := make([]codex.Model, 0, len(raw))
	byID := map[string]int{}
	for _, m := range raw {
		if !s.obsolete(m.Model) {
			byID[m.Model] = len(models)
			models = append(models, m)
		}
	}
	for _, p := range s.data.Providers {
		for _, m := range p.Models {
			id := dshID(p.ID, m.ID)
			name := m.Name
			if name == "" {
				name = m.ID
			}
			label := providerName(p) + " / " + name
			i, ok := byID[id]
			if !ok {
				i = len(models)
				models = append(models, codex.Model{Model: id, ID: id})
			}
			model := &models[i]
			model.DisplayName = label
			// An explicit empty catalog supersedes stale ACP options after
			// the user removes a declaration. Official models use ACP.
			if m.Efforts != nil && p.ID != officialDSH {
				model.DefaultEffort = m.DefaultEffort
				model.Efforts = nil
				if len(m.Efforts) > 0 && m.DefaultEffort == "" && !slices.Contains(m.Efforts, "off") {
					model.Efforts = append(model.Efforts, codex.ReasoningEffort{})
				}
				for _, k := range m.Efforts {
					model.Efforts = append(model.Efforts, codex.ReasoningEffort{Effort: k})
				}
			}
		}
	}
	return models
}

func (a *App) editProvider(p deepseek.Provider, remove bool) {
	p.Models = slices.Clone(p.Models)
	protocol := p.API
	if protocol == "" {
		protocol = "自动"
	}
	a.settingsForm = &settingsForm{remove: remove, provider: &providerDraft{p: p, editing: -1, providerType: "自定义 API", protocol: protocol}}
}
func (a *App) providerPage(raw []codex.Model) {
	if f := a.settingsForm; f != nil && f.provider != nil {
		a.providerForm(f)
		return
	}
	s := &a.providers
	models := a.visibleModels(dshKind, raw)
	choice := a.choiceFor(dshKind).dshDefault(models)
	groups := map[string][]codex.Model{}
	providers := slices.Clone(s.data.Providers)
	for _, m := range models {
		id, _ := splitDSH(m.Model)
		if !slices.ContainsFunc(providers, func(p deepseek.Provider) bool { return p.ID == id }) {
			providers = append(providers, deepseek.Provider{ID: id, Name: id})
		}
		groups[id] = append(groups[id], m)
	}
	settingsCard(kit.CPU, "模型提供商", func() {
		if s.busy {
			ui.Spinner().Style(style.Width(16), style.Height(16))
		} else {
			kit.IconButton(kit.Refresh, "刷新", a.action(a.loadProviders)).Label("刷新提供商")
		}
		kit.SecondaryButton("添加提供商", a.action(func() {
			a.editProvider(deepseek.Provider{API: "openai-completions"}, false)
		})).Disabled(s.busy || s.err != "")
	}, func() {
		if s.err != "" {
			settingsHint(s.err)
		}
		if len(models) == 0 {
			settingsHint("未配置模型时使用 Harness 会话默认值。")
		}

		if options, selected := choice.efforts(dshKind, models); len(options) > 1 {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text("推理强度").Style(style.FontSize(design.SizeMD), style.TextColor(design.Ink), style.Grow(1))
				effort := ui.NewSignal(engineEffortLabel(dshKind, selected))
				a.effortSlider(dshKind, models, choice, effort)
				ui.Text(effort).Style(style.FontSize(design.SizeSM), style.TextColor(design.Ink2))
			})
		}
		a.searchSettings(len(models), "搜索提供商或模型", func() {
			for _, p := range providers {
				label := providerName(p)
				if label == "" {
					label = "会话模型"
				}
				list := groups[p.ID]
				search := strings.TrimSpace(a.settingsQuery) != ""
				if search && !a.matchesSettings(label+" "+p.ID) {
					list = slices.DeleteFunc(slices.Clone(list), func(m codex.Model) bool { return !a.matchesSettings(m.DisplayName + " " + m.Model) })
					if len(list) == 0 {
						continue
					}
				}
				kit.Hairline()
				ui.Column().Key(p.ID).Style(style.Gap(4)).Children(func() {
					open := search || s.expanded == p.ID || p.Source == ""
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						b := ui.ButtonBase().Style(style.Grow(1), style.Height(36), style.Gap(8), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Label(label)
						b.Children(func() {
							ic := kit.ChevronRight
							if open {
								ic = kit.ChevronDown
							}
							ui.Icon(ic).Style(style.FontSize(12), style.TextColor(design.Ink2))
							ui.Text(label).Style(style.FontSize(design.SizeMD), style.FontWeight(600), style.TextColor(design.Ink), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(185))
							if len(list) == 0 && p.Inherited {
								settingsHint("自动发现")
							} else {
								settingsHint(fmt.Sprintf("%d 个模型", len(list)))
							}
							if p.Source != "" {
								source := map[string]string{"home": "共享", "acp": "ACP", "web": "Web", "tui": "TUI"}[p.Source]
								kit.Tag(source, design.Ink2, design.Field)
							}
						})
						b.OnClick(a.action(func() {
							if open {
								s.expanded = ""
							} else {
								s.expanded = p.ID
							}
						}))
						if p.Source != "" {
							kit.QuietButton("连接配置", a.action(func() { a.editProvider(p, false) })).Label("连接配置 " + p.ID).Disabled(s.busy)
							kit.QuietButton("管理模型", a.action(func() { a.editProviderModels(p, false) })).Label("管理模型 " + p.ID).Disabled(s.busy)
							if p.ID != officialDSH {
								kit.IconButton(kit.Trash, "删除提供商", a.action(func() { a.editProvider(p, true) })).Label("删除提供商 " + p.ID).Disabled(s.busy)
							}
						}
					})
					if open {
						if p.Shadowed {
							settingsHint("其他配置中有同名提供商，当前仅使用上方来源。")
						}
						if p.Source != "" {
							ui.Row().Style(style.Padding(0, 14, 0, 14), style.Align(style.Center)).Children(func() {
								if len(list) == 0 {
									if p.Inherited {
										settingsHint("会话启动后自动发现模型。")
									} else {
										settingsHint("已保存连接，添加首个模型后自动启用。")
									}
								}
								ui.Spacer().Style(style.Grow(1))
								kit.SecondaryButton("添加模型", a.action(func() { a.editProviderModels(p, true) })).Label("添加模型 " + p.ID).Disabled(s.busy)
							})
						}
						for _, m := range list {
							name := m.DisplayName
							if _, short, ok := strings.Cut(name, " / "); ok {
								name = short
							}
							if name == "" {
								name = m.Model
							}
							ui.Column().Key(m.Model).Style(style.Padding(0, 14, 0, 14)).Children(func() {
								a.settingsRadio(name, "", choice.Model == m.Model, func() { a.setChoice(dshKind, models, engineChoice{Model: m.Model}) })
							})
						}
					}
				})
			}
		})
	})
}

var providerID = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func validateProvider(p deepseek.Provider, builtins []string) error {
	if p.Source == "" && !providerID.MatchString(p.ID) {
		return errors.New("提供商 ID 请使用小写字母、数字和连字符")
	}
	custom := p.ID != officialDSH && !slices.Contains(builtins, p.ID)
	if p.URL != "" || custom {
		u, err := url.Parse(p.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" {
			return errors.New("请填写有效的 HTTP(S) 基础 URL")
		}
	}
	if custom && p.API == "" {
		return errors.New("请选择 API 协议")
	}

	return nil
}

func validateProviderModels(models []deepseek.ProviderModel) error {
	seen := map[string]bool{}
	for _, m := range models {
		if strings.TrimSpace(m.ID) == "" || m.ID != strings.TrimSpace(m.ID) || seen[m.ID] {
			return errors.New("请检查模型列表中的空白或重复 ID")
		}
		seen[m.ID] = true
		for _, v := range []string{m.ContextWindow, m.MaxTokens} {
			if v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 || n > 1<<31 {
					return errors.New("上下文窗口和输出上限请填写正整数")
				}
			}
		}
	}
	return nil
}

func (a *App) submitProvider(f *settingsForm, action string) error {
	d := f.provider
	p := d.p
	p.Name = strings.TrimSpace(p.Name)
	p.URL = strings.TrimSpace(p.URL)
	p.ID = strings.TrimSpace(p.ID)
	if action == "models" {
		if err := validateProviderModels(p.Models); err != nil {
			return err
		}
	} else if action != "delete" {
		if p.Source == "" && !d.preset && (p.ID == officialDSH || slices.Contains(a.providers.data.Builtins, p.ID)) {
			return errors.New("此 ID 已被内置提供商占用，请从提供商列表选择或更换 ID")
		}
		if err := validateProvider(p, a.providers.data.Builtins); err != nil {
			return err
		}
	}
	p.Models = slices.Clone(p.Models)
	req := deepseek.ProviderRequest{Provider: p, Revision: a.providers.data.Revision, Action: action, Key: d.key}
	path := a.backends[dshKind].BinaryPath()
	f.busy = true
	f.err = ""
	d.message = ""
	go func() {
		result, err := deepseek.Providers(context.Background(), path, req)
		a.update(func() {
			if err == nil && action != "test" {
				a.providers.expanded = p.ID
				a.loadProviders()
			}
			if a.settingsForm != f {
				return
			}
			f.busy = false
			if err != nil {
				f.err = err.Error()
				return
			}
			if action == "test" {
				d.message = result.Message
				return
			}
			a.settingsForm = nil
		})
	}()
	return nil
}

func (a *App) providerForm(f *settingsForm) {
	d := f.provider
	p := &d.p
	if d.picker != nil {
		a.modelPickerPage(f)
		return
	}
	title := "连接配置 · " + providerName(*p)
	if d.models {
		title = "管理模型 · " + providerName(*p)
	}
	if p.Source == "" {
		title = "添加提供商"
	}
	if f.remove {
		title = "删除提供商"
	}
	a.settingsFormCard(kit.CPU, title, f, func() {
		if f.remove {
			settingsHint("从 Harness 删除「" + providerName(*p) + "」及其模型？凭据会保留。")
			if p.Shadowed {
				settingsHint("删除后将恢复其他来源的同名配置。")
			}
			return
		}
		builtins := a.providers.data.Builtins
		builtin := d.preset || p.Source != "" && slices.Contains(builtins, p.ID)
		if d.models {
			a.providerModels(d, builtin)
			return
		}
		if p.Source == "" {
			a.settingsSelect("提供商", &d.providerType, append([]string{"自定义 API"}, builtins...), func(v string) {
				d.preset = v != "自定义 API"
				d.protocol = "自动"
				d.key = ""
				d.message = ""
				if v == "自定义 API" {
					d.protocol = "openai-completions"
					*p = deepseek.Provider{API: "openai-completions"}
					d.editing = -1
					return
				}
				*p = deepseek.Provider{ID: v, Inherited: true}
				d.editing = -1
			})
			settingsHint("保存连接后，可在此提供商下添加多个模型。")
		} else {
			settingsHint(p.ID + "  ·  " + p.Source + "  ·  修改将写回原配置")
		}

		if p.ID != officialDSH {
			ui.Row().Style(style.Gap(10)).Children(func() {
				if p.Source == "" && !builtin {
					ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("提供商 ID", "my-gateway", &p.ID) })
				}
				ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("显示名称", "默认使用提供商 ID", &p.Name) })
			})
		}
		if p.ID != officialDSH {
			protocols := []string{"openai-completions", "openai-responses", "anthropic-messages", "google-generative-ai"}
			if builtin {
				protocols = append([]string{"自动"}, protocols...)
			}
			a.settingsSelect("API 协议", &d.protocol, protocols, func(v string) {
				if v == "自动" {
					v = ""
				}
				p.API = v
			})
		}
		hint := "https://gateway.example/v1"
		if builtin || p.ID == officialDSH {
			hint = "留空使用默认地址"
		}
		a.settingsInput("基础 URL", hint, &p.URL)
		ui.Column().Style(style.Gap(6)).Children(func() {
			label := "API Key"
			if p.Ref != "" {
				label += "  ·  " + p.Ref
			}
			settingsHint(label)
			hint := "留空沿用 Harness 凭据或环境变量"
			if p.Stored {
				hint = "已保存 · 输入新密钥可替换"
			}
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.TextInput(a.inputSignal(&d.key)).Password(true).Placeholder(hint).Label("输入 API Key").Style(style.Height(34), style.Grow(1), style.FontSize(design.SizeMD))
				kit.SecondaryButton("测试连接", a.action(func() {
					if err := a.submitProvider(f, "test"); err != nil {
						f.err = err.Error()
					}
				}))
			})
			if p.Source != "" {
				settingsHint("密钥由 Harness 管理。更换地址前，请确认新地址可信。")
			}
			if d.message != "" {
				settingsHint(d.message)
			}
		})
	}, func() error {
		action := "connection"
		if d.models {
			action = "models"
		}
		if f.remove {
			action = "delete"
		}
		return a.submitProvider(f, action)
	})
}

func (a *App) editProviderModels(p deepseek.Provider, add bool) {
	a.editProvider(p, false)
	d := a.settingsForm.provider
	d.models = true
	if add {
		a.discoverModels(d, true)
	}
}
func (d *providerDraft) addModel() {
	for i, m := range d.p.Models {
		if strings.TrimSpace(m.ID) == "" {
			d.editing = i
			return
		}
	}
	d.p.Inherited = false
	d.p.Models = append([]deepseek.ProviderModel{{}}, d.p.Models...)
	d.editing = 0
	d.advanced = false
}
func (a *App) providerModels(d *providerDraft, builtin bool) {
	p := &d.p
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		ui.Text("模型").Style(style.FontSize(design.SizeMD), style.FontWeight(600), style.TextColor(design.Ink), style.Grow(1))
		if (builtin || p.ID == officialDSH) && !p.Inherited {
			kit.QuietButton("恢复默认", a.action(func() { p.Models = nil; p.Inherited = false; d.editing = -1 }))
		}
		kit.SecondaryButton("添加模型", a.action(func() { a.discoverModels(d, false) }))
	})
	if builtin || p.ID == officialDSH {
		if p.Inherited || len(p.Models) == 0 {
			settingsHint("使用 Harness 默认目录。修改模型后将使用自定义列表。")
		}
	}
	if !builtin && p.ID != officialDSH && len(p.Models) == 0 {
		settingsHint("暂无模型。保存后保留连接，添加模型后自动启用。")
	}

	for i := range p.Models {
		m := &p.Models[i]
		ui.Column().Key(i).Style(style.Gap(8)).Children(func() {
			if i == d.editing {
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("模型 ID", "服务返回的模型 ID", &m.ID) })
					ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("模型名称", "可选", &m.Name) })
				})
				if p.ID != officialDSH {
					a.modelThinking(m, p.API)
				}
				if d.advanced {
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("上下文窗口", "默认", &m.ContextWindow) })
						ui.Column().Style(style.Grow(1)).Children(func() { a.settingsInput("最大输出 Token", "默认", &m.MaxTokens) })
					})
				}
			}
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				if i == d.editing {
					text := "高级参数"
					if d.advanced {
						text = "收起参数"
					}
					kit.QuietButton(text, a.action(func() { d.advanced = !d.advanced }))
					ui.Spacer().Style(style.Grow(1))
					kit.QuietButton("完成", a.action(func() { d.editing = -1 })).Disabled(strings.TrimSpace(m.ID) == "")
				} else {
					label := m.ID
					if m.Name != "" {
						label = m.Name + " · " + m.ID
					}
					ui.Text(label).Style(style.Grow(1), style.FontSize(design.SizeMD), style.TextColor(design.Ink), style.SingleLine(true), style.Ellipsis("…"))
					kit.QuietButton("编辑", a.action(func() { p.Inherited = false; d.editing = i; d.advanced = false })).Label("编辑模型 " + m.ID)
				}
				kit.IconButton(kit.Trash, "删除模型", a.action(func() { p.Inherited = false; p.Models = slices.Delete(p.Models, i, i+1); d.editing = -1 })).Label("删除模型 " + m.ID)
			})
		})
	}
}

func (a *App) modelThinking(m *deepseek.ProviderModel, api string) {
	a.settingsSwitch("思考档位", "仅选择接口支持的档位。关闭后沿用提供商默认设置。", len(m.Efforts) > 0, func(on bool) {
		m.EffortsChanged = true
		m.Efforts = nil
		if on {
			m.Efforts = []string{"low", "medium", "high"}
		}
	})
	if len(m.Efforts) == 0 {
		return
	}
	levels := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	if api == "google-generative-ai" {
		levels = levels[1:6]
	}
	ui.Row().Style(style.Gap(5)).Children(func() {
		for _, level := range levels {
			active := slices.Contains(m.Efforts, level)
			label := engineEffortLabel(dshKind, level)
			if active {
				label = "✓ " + label
			}
			kit.QuietButton(label, a.action(func() {
				next := []string{}
				for _, k := range levels {
					if slices.Contains(m.Efforts, k) != (k == level) {
						next = append(next, k)
					}
				}
				if len(next) == 0 || (len(next) == 1 && next[0] == "off") {
					return
				}
				m.Efforts = next
				m.EffortsChanged = true
			})).Tooltip(level).AccessSelected(active)
		}
	})
}
