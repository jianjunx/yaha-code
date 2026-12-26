package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
	"my-codex/internal/workspace"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type localSkillList struct {
	kind       agentapi.Kind
	root       string
	project    string
	skills     []settingsSkill
	busy       bool
	err        string
	generation int
}

func skillRoot(kind agentapi.Kind, root string, global bool) string {
	dir := ".agents"
	switch kind {
	case agentapi.KindClaude:
		dir = ".claude"
	case agentapi.KindDeepSeek:
		dir = ".dsh"
	}
	if global {
		if kind == agentapi.KindClaude && filepath.IsAbs(os.Getenv("CLAUDE_CONFIG_DIR")) {
			return filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "skills")
		}
		if kind == agentapi.KindDeepSeek && filepath.IsAbs(os.Getenv("DSH_HOME")) {
			return filepath.Join(os.Getenv("DSH_HOME"), "skills")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = home
	}
	if !filepath.IsAbs(root) {
		return ""
	}
	return filepath.Join(root, dir, "skills")
}

// Never write through a symlink supplied by a project or an imported bundle.
func checkSkillPath(base string, paths ...string) error {
	if !filepath.IsAbs(base) {
		return errors.New("技能目录不可用")
	}
	for _, path := range append([]string{filepath.Dir(base), base}, paths...) {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("请在源目录编辑链接技能")
		}
	}
	return nil
}

func scanSkills(kind agentapi.Kind, root string) ([]settingsSkill, error) {
	var skills []settingsSkill
	for _, global := range []bool{false, true} {
		base := skillRoot(kind, root, global)
		if base == "" {
			continue
		}
		entries, err := os.ReadDir(base)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			path := filepath.Join(base, entry.Name(), "SKILL.md")
			if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
				continue
			}
			skills = append(skills, settingsSkill{Name: entry.Name(), Path: path, Enabled: true})
		}
	}
	return skills, nil
}

func (a *App) loadLocalSkills(kind agentapi.Kind) {
	root := a.workdir()
	generation := a.localSkills.generation + 1
	a.localSkills = localSkillList{root: root, kind: kind, busy: true, generation: generation}
	go func() {
		project := root
		if kind == agentapi.KindDeepSeek {
			project = workspace.Root(root)
		}
		skills, err := scanSkills(kind, project)
		a.update(func() {
			if a.localSkills.generation != generation || root != a.workdir() {
				return
			}
			a.localSkills.busy = false
			a.localSkills.project = project
			a.localSkills.skills = skills
			if err != nil {
				a.localSkills.err = err.Error()
			}
		})
	}()
}

func (a *App) localSkillSettings(kind agentapi.Kind) {
	x := a.localSkills
	if x.kind != kind || x.root != a.workdir() {
		return
	}

	if x.err != "" {
		ui.Text(x.err).Style(s.TextColor(design.RedInk))
	}
	if x.busy {
		settingsHint("正在读取技能…")
	}
	a.skillList(kind, x.skills, x.busy)
}

var skillName = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func saveSkill(kind agentapi.Kind, root string, f settingsForm) error {
	name := strings.TrimSpace(f.name)
	body := []byte(f.detail)
	if !utf8.Valid(body) || strings.ContainsRune(f.detail, 0) || strings.TrimSpace(f.detail) == "" {
		return errors.New("请填写技能指令")
	}
	if f.original != "" {
		folder := removableSkill(kind, root, settingsSkill{Path: f.original})
		if folder == "" {
			return errors.New("技能不属于此 Agent")
		}
		if err := checkSkillPath(filepath.Dir(folder), folder, f.original); err != nil {
			return err
		}
		if !strings.HasPrefix(f.detail, "---") || !strings.Contains(strings.ReplaceAll(f.detail, "\r\n", "\n"), "\n---") {
			return errors.New("请保留 SKILL.md 的元数据区")
		}
		return writeSettingsFile(f.original, f.expected, body, "技能文件")
	}
	if len(name) > 64 || !skillName.MatchString(name) {
		return errors.New("名称限 64 位小写字母、数字和连字符")
	}
	desc := strings.TrimSpace(f.target)
	if desc == "" || len([]rune(desc)) > 1024 {
		return errors.New("请填写不超过 1024 字的描述")
	}
	base := skillRoot(kind, root, f.global)
	if err := checkSkillPath(base); err != nil {
		return err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	folder := filepath.Join(base, name)
	if err := os.Mkdir(folder, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("已有同名技能")
		}
		return err
	}
	quoted, _ := json.Marshal(desc)
	data := fmt.Appendf(nil, "---\nname: %s\ndescription: %s\n---\n\n%s\n", name, quoted, strings.TrimSpace(f.detail))
	if err := writeSettingsFile(filepath.Join(folder, "SKILL.md"), nil, data, "技能文件"); err != nil {
		_ = os.Remove(folder)
		return err
	}
	return nil
}

func (a *App) skillJob(kind agentapi.Kind, f *settingsForm, job func() error) {
	root := a.workdir()
	if f != nil {
		f.busy = true
	}
	go func() {
		err := job()
		a.update(func() {
			if root != a.workdir() {
				return
			}
			if f != nil && a.settingsForm == f {
				f.busy = false
				if err != nil {
					f.err = err.Error()
					return
				}
				a.settingsForm = nil
			}
			if a.settingsEngine(a.settingsTab) != kind || a.settingsSection != sectionSkills {
				return
			}
			if kind == agentapi.KindCodex {
				if err != nil {
					a.extensionSettings.err = err.Error()
					return
				}
				a.dollars.generation++
				a.dollars.loaded, a.dollars.failed, a.dollars.loading = time.Time{}, false, 0
				a.refreshExtensions()
			} else {
				if err != nil {
					a.localSkills.err = err.Error()
					return
				}
				a.loadLocalSkills(kind)
			}
		})
	}()
}

func (a *App) editSkill(kind agentapi.Kind, root string, skill settingsSkill) {
	cwd := a.workdir()
	f := &settingsForm{name: skill.Name, original: skill.Path, busy: true}
	a.settingsForm = f
	go func() {
		folder := removableSkill(kind, root, skill)
		err := checkSkillPath(filepath.Dir(folder), folder, skill.Path)
		var data []byte
		if err == nil {
			var info os.FileInfo
			info, err = os.Lstat(skill.Path)
			if err == nil && (!info.Mode().IsRegular() || info.Size() > 1<<20) {
				err = errors.New("仅支持 1 MB 内的普通文本文件")
			}
			if err == nil {
				data, err = os.ReadFile(skill.Path)
			}
			if err == nil && !utf8.Valid(data) {
				err = errors.New("技能文件需要 UTF-8 编码")
			}
		}
		a.update(func() {
			if a.settingsForm != f || cwd != a.workdir() {
				return
			}
			f.busy = false
			if err != nil {
				f.err = err.Error()
				return
			}
			f.expected, f.detail = data, string(data)
		})
	}()
}

func (a *App) skillList(kind agentapi.Kind, skills []settingsSkill, busy bool) {
	root := a.workdir()
	if kind == agentapi.KindDeepSeek && a.localSkills.project != "" {
		root = a.localSkills.project
	}

	if f := a.settingsForm; f != nil {
		title := "新建技能"
		if f.original != "" {
			title = "编辑技能 · " + f.name
		}
		a.settingsFormCard(kit.Book, title, f, func() {
			if f.original == "" {
				scope := 0
				if f.global {
					scope = 1
				}
				kit.Segmented([]string{"当前项目", "全局"}, scope, func(i int) { defer a.refresh(); f.global = i == 1 })
				ui.Text(skillRoot(kind, root, f.global)).Style(s.Font(design.Mono), s.FontSize(design.SizeXS), s.TextColor(design.Ink2)).Selectable()
				a.settingsInput("名称", "例如 code-review", &f.name)
				a.settingsInput("描述", "何时使用这个技能", &f.target)
				a.settingsArea("技能指令", "用 Markdown 编写具体步骤", &f.detail, 4)
			} else {
				ui.Text(f.original).Style(s.Font(design.Mono), s.FontSize(design.SizeXS), s.TextColor(design.Ink2)).Selectable()
				if f.expected == nil {
					return
				}
				a.settingsArea("SKILL.md", "保留文件头中的名称和描述", &f.detail, 9)
			}
		}, func() error {
			if f.original != "" && f.expected == nil {
				return errors.New("请重新载入此技能")
			}
			snapshot := *f
			a.skillJob(kind, f, func() error { return saveSkill(kind, root, snapshot) })
			return nil
		})
		return
	}
	settingsCard(kit.Book, "Skills", func() {
		b := kit.QuietButton("导入目录", nil).Disabled(busy)
		b.PopoverMenuButton(func(menu *ui.Menu) {
			for i, title := range []string{"导入当前项目", "导入全局"} {
				menu.Item(title).OnClick(a.action(func() {
					target := skillRoot(kind, root, i == 1)
					a.skillJob(kind, nil, func() error { return importSkill(root, target) })
				}))
			}
		})
		kit.SecondaryButton("新建技能", a.action(func() { a.settingsForm = &settingsForm{} })).Disabled(busy)
	}, func() {
		switch kind {
		case agentapi.KindCodex:
			settingsHint("新技能写入 .agents/skills，其他兼容工具也可以发现。")
		case agentapi.KindClaude:
			settingsHint("管理 .claude/skills 下的项目和个人技能。插件技能请在扩展中查看。")
		case agentapi.KindDeepSeek:
			settingsHint("管理 .dsh/skills 下的独立技能。共享的 .agents/skills 目录保持原样。")
		}
		a.searchSettings(len(skills), "搜索技能", func() {
			shown := 0
			for _, skill := range skills {
				if !a.matchesSettings(skill.Name) {
					continue
				}
				shown++
				ui.Row().Key(skill.Path).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(skill.Name).Style(s.Grow(1), s.FontSize(design.SizeMD), s.SingleLine(true), s.Ellipsis("…")).Tooltip(skill.Path)
					folder := removableSkill(kind, root, skill)
					scope := "全局"
					if folder == "" {
						scope = "托管"
					} else if filepath.Dir(folder) == skillRoot(kind, root, false) {
						scope = "项目"
					}
					kit.Tag(scope, design.Ink2, design.Field)
					if kind == agentapi.KindCodex {
						a.extensionSwitch(skill.Name+" 启用", skill.Enabled, busy, func(enabled bool) {
							a.extensionJob(func(ctx context.Context, cli *codex.Client) error {
								return cli.Call(ctx, "skills/config/write", map[string]any{"path": skill.Path, "enabled": enabled}, nil)
							})
						})
					}
					if folder != "" {
						kit.QuietButton("编辑", a.action(func() { a.editSkill(kind, root, skill) })).Label("编辑技能 " + skill.Name).Disabled(busy)
						kit.IconButton(kit.Trash, "删除 "+skill.Name, a.action(func() {
							a.skillJob(kind, nil, func() error {
								if err := checkSkillPath(filepath.Dir(folder), folder, skill.Path); err != nil {
									return err
								}
								return trashSkill(folder)
							})
						})).Label("删除 " + skill.Name).Disabled(busy)
					}
				})
			}
			if shown == 0 && !busy {
				settingsHint("暂无匹配的技能")
			}
		})
	})
}
