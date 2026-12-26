package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type hookRecord map[string]json.RawMessage

type hookDocument struct {
	path   string
	data   []byte
	fields hookRecord
	events map[string][]hookRecord
	err    error
}

type hookEditorState struct {
	root         string
	docs         [2]hookDocument
	loaded, busy bool
	draft        *hookDraft
	err          string
}

type hookDraft struct {
	eventLabel                               string
	scope, group, index                      int
	event, matcher, command, status, timeout string
}

var hookEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "SubagentStart", "SubagentStop", "Stop", "Interrupt", "PreCompact", "PostCompact", "SessionEnd", "PreModelRequest", "PostModelRequest"}

var hookEventLabels = map[string]string{
	"SessionStart": "会话开始", "SessionEnd": "会话结束", "UserPromptSubmit": "提交提示词",
	"PreToolUse": "调用工具前", "PostToolUse": "调用工具后", "PermissionRequest": "请求权限",
	"SubagentStart": "子智能体启动", "SubagentStop": "子智能体停止", "Stop": "回复结束",
	"Interrupt": "中断", "PreCompact": "压缩上下文前", "PostCompact": "压缩上下文后",
	"PreModelRequest": "请求模型前", "PostModelRequest": "请求模型后",
}

func hookEventLabel(event string) string {
	if event != "" {
		normalized := strings.ToUpper(event[:1]) + event[1:]
		if label := hookEventLabels[normalized]; label != "" {
			return label
		}
	}
	return event
}

func settingsError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "Codex 响应超时，可重试。"
	}
	return err.Error()
}

func hookString(record hookRecord, key string) string {
	var value string
	_ = json.Unmarshal(record[key], &value)
	return value
}

func (doc hookDocument) handlers(event string, group int) []hookRecord {
	var rows []hookRecord
	_ = json.Unmarshal(doc.events[event][group]["hooks"], &rows)
	return rows
}

func readHookDocument(path string) hookDocument {
	doc := hookDocument{path: path, fields: make(hookRecord), events: make(map[string][]hookRecord)}
	if path == "" {
		doc.err = errors.New("无法定位 Codex 配置目录")
		return doc
	}
	doc.data, doc.err = os.ReadFile(path)
	if errors.Is(doc.err, os.ErrNotExist) {
		doc.err = nil
	}
	if doc.err == nil && len(doc.data) != 0 {
		if err := json.Unmarshal(doc.data, &doc.fields); err != nil || doc.fields == nil {
			doc.err = errors.New("钩子配置格式无效")
			return doc
		}
		if raw := doc.fields["hooks"]; len(raw) != 0 {
			if err := json.Unmarshal(raw, &doc.events); err != nil {
				doc.err = errors.New("钩子列表格式无效")
			}
			if doc.events == nil {
				doc.events = make(map[string][]hookRecord)
			}
		}
	}
	return doc
}

func projectHookPresence(root string) (bool, error) {
	if root == "" {
		return false, nil
	}
	doc := readHookDocument(filepath.Join(root, ".codex", "hooks.json"))
	if doc.err != nil {
		return false, doc.err
	}
	for event, groups := range doc.events {
		for group := range groups {
			if len(doc.handlers(event, group)) > 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

func (a *App) refreshHookSettings() {
	state := &a.hookEditor
	if state.busy {
		return
	}
	root := a.workdir()
	if state.root != root {
		*state = hookEditorState{root: root}
	}
	state.busy = true
	state.err = ""
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		if dir, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(dir, ".codex")
		}
	}
	global := ""
	if home != "" {
		global = filepath.Join(home, "hooks.json")
	}
	a.loadHooks(true)
	go func() {
		docs := [2]hookDocument{readHookDocument(global), readHookDocument(filepath.Join(root, ".codex", "hooks.json"))}
		a.update(func() {
			if state.root != root {
				return
			}
			state.docs = docs
			state.loaded = true
			state.busy = false
		})
	}()
}

func (a *App) hookSettings() {
	state := &a.hookEditor
	review := a.hookReview
	for scope, title := range []string{"全局钩子", "项目钩子"} {
		settingsCard(kit.Wrench, title, func() {
			if state.loaded && !state.busy && state.root == a.workdir() && state.docs[scope].err == nil {
				kit.QuietButton("添加钩子", a.action(func() { state.draft = &hookDraft{scope: scope, event: hookEvents[0], group: -1} }))
			}
			if scope == 0 {
				kit.QuietButton("刷新", a.action(a.refreshHookSettings))
			}
		}, func() {
			if !state.loaded || state.root != a.workdir() {
				ui.Text("正在读取本地钩子…").Style(s.TextColor(design.Muted))
				return
			}
			doc := state.docs[scope]

			if doc.err != nil {
				ui.Text(settingsError(doc.err)).Style(s.TextColor(design.RedInk))
				return
			}

			if len(doc.events) == 0 {
				ui.Text("暂无本地钩子").Style(s.TextColor(design.Muted))
			}

			for _, event := range slices.Sorted(maps.Keys(doc.events)) {
				for group := range doc.events[event] {
					for index, record := range doc.handlers(event, group) {
						key := fmt.Sprintf("%s:%d:%d", event, group, index)
						ui.Row().Key(key).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(hookEventLabel(event)).Style(s.Grow(1), s.FontWeight(600))
							label := hookString(record, "statusMessage")
							if label == "" {
								switch hookString(record, "type") {
								case "command":
									label = "运行命令"
								case "mcpTool":
									label = "调用 MCP 工具"
								default:
									label = "钩子处理程序"
								}
							}
							ui.Text(label).Style(s.FontSize(11), s.TextColor(design.Muted), s.SingleLine(true), s.Ellipsis("…"))
							matched := false
							if review != nil && review.root == state.root {
								for _, hook := range review.hooks {
									if filepath.Clean(hook.SourcePath) == filepath.Clean(doc.path) && strings.EqualFold(hook.EventName, event) && strings.HasSuffix(hook.Key, fmt.Sprintf(":%d:%d", group, index)) {
										a.hookSwitch(review, hook)
										matched = true
										break
									}
								}
							}
							if !matched {
								a.extensionSwitch(hookEventLabel(event)+" 启用（状态不可用）", false, true, func(bool) {})
							}

							kit.IconButton(kit.Trash, "删除钩子", a.action(func() {
								a.saveHookDraft(hookDraft{scope: scope, event: event, group: group, index: index}, true)
							})).Label("删除钩子").Disabled(state.busy)

						})
					}
				}
			}

			if review != nil && review.settings && review.root == state.root {
				source := "user"
				if scope == 1 {
					source = "project"
				}
				for _, hook := range review.hooks {
					if hook.Source != source {
						continue
					}
					if filepath.Clean(hook.SourcePath) != filepath.Clean(doc.path) {
						ui.Row().Key(hook.Key).Style(s.Align(s.Center)).Children(func() {
							ui.Text(hookEventLabel(hook.EventName)+" · 来自其他配置").Style(s.Grow(1), s.TextColor(design.Muted))
							a.hookSwitch(review, hook)
						})
					}

				}
			}
			if draft := state.draft; draft != nil && draft.scope == scope {
				a.hookForm(draft)
			}

			if scope == 0 && state.err != "" {
				ui.Text(state.err).Style(s.TextColor(design.RedInk))
			}
		})
	}
	settingsCard(kit.Layers, "插件钩子", nil, func() {
		if review == nil || !review.settings || review.root != state.root {
			ui.Text("连接 Codex 后可查看").Style(s.TextColor(design.Muted))
			return
		}

		if review.err != "" {
			ui.Text("暂时无法读取 Codex 钩子状态，请刷新重试。").Style(s.TextColor(design.Muted))
			return
		}

		if review.busy {
			ui.Text("正在读取 Codex 状态…").Style(s.TextColor(design.Muted))
			return
		}
		found := false

		for _, hook := range review.hooks {
			if hook.Source == "user" || hook.Source == "project" {
				continue
			}
			found = true
			ui.Row().Key(hook.Key).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(hookEventLabel(hook.EventName)).Style(s.Grow(1))
				ui.Text(hook.PluginID).Style(s.FontSize(11), s.TextColor(design.Muted))
				a.hookSwitch(review, hook)
			})
		}
		if !found {
			ui.Text("暂无钩子").Style(s.TextColor(design.Muted))
		}
	})
}

func (a *App) hookForm(draft *hookDraft) {
	kit.Hairline()

	if draft.group < 0 {
		if draft.eventLabel == "" {
			draft.eventLabel = hookEventLabel(draft.event)
		}
		labels := make([]string, len(hookEvents))
		for i, event := range hookEvents {
			labels[i] = hookEventLabel(event)
		}
		a.settingsSelect("触发事件", &draft.eventLabel, labels, func(v string) {
			if i := slices.Index(labels, v); i >= 0 {
				draft.event = hookEvents[i]
			}
		})

		ui.TextInput(a.inputSignal(&draft.matcher)).Placeholder("匹配条件（可选）")
	} else {
		ui.Text("触发事件 · " + hookEventLabel(draft.event)).Style(s.FontWeight(600))
		if draft.matcher != "" {
			ui.Text("匹配条件 · " + draft.matcher).Style(s.TextColor(design.Muted))
		}
	}

	ui.TextInput(a.inputSignal(&draft.command)).Placeholder("执行命令")

	ui.TextInput(a.inputSignal(&draft.status)).Placeholder("运行时显示的说明（可选）")

	ui.TextInput(a.inputSignal(&draft.timeout)).Placeholder("超时秒数（可选）")
	ui.Row().Style(s.Gap(8)).Children(func() {
		kit.QuietButton("保存钩子", a.action(func() { a.saveHookDraft(*draft, false) }))
		if draft.group >= 0 {
			kit.IconButton(kit.Trash, "删除钩子", a.action(func() { a.saveHookDraft(*draft, true) }))
		}
		kit.QuietButton("取消", a.action(func() { a.hookEditor.draft = nil; a.hookEditor.err = "" }))
	})
}

func (a *App) saveHookDraft(draft hookDraft, remove bool) {
	state := &a.hookEditor
	if state.busy || state.root != a.workdir() {
		return
	}
	path := state.docs[draft.scope].path
	expected := state.docs[draft.scope].data
	root := state.root
	cli := a.settingsCodexClient()
	state.busy = true
	state.err = ""
	go func() {
		var err error
		if remove {
			confirmed, confirmErr := confirmExtensionRemoval("删除钩子", draft.event, "删除")
			if confirmErr != nil || !confirmed {
				a.update(func() {
					state.busy = false
					if confirmErr != nil {
						state.err = settingsError(confirmErr)
					}
				})
				return
			}
		}
		if remove {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err = deleteHookDraft(ctx, cli, root, path, expected, draft)
		} else {
			err = writeHookDraft(path, expected, draft, false)
		}
		a.update(func() {
			if state.root != root || a.workdir() != root {
				return
			}
			state.busy = false
			if err != nil {
				state.err = settingsError(err)
				return
			}
			state.draft = nil
			a.refreshHookSettings()
		})
	}()
}

func hookDraftData(path string, expected []byte, draft hookDraft, remove bool) ([]byte, error) {
	doc := readHookDocument(path)
	if doc.err != nil {
		return nil, doc.err
	}
	if !bytes.Equal(doc.data, expected) {
		return nil, errors.New("钩子配置" + "已更改，请刷新后重试")
	}
	groups := doc.events[draft.event]
	if draft.group < -1 || draft.group >= len(groups) || (remove && draft.group < 0) {
		return nil, errors.New("钩子已更改，请刷新后重试")
	}
	var group hookRecord
	var handlers []hookRecord
	if draft.group >= 0 {
		group = groups[draft.group]
		handlers = doc.handlers(draft.event, draft.group)
		if group == nil || draft.index < 0 || draft.index >= len(handlers) || handlers[draft.index] == nil {
			return nil, errors.New("钩子已更改，请刷新后重试")
		}
	} else {
		group = make(hookRecord)
	}
	encode := func(value any) json.RawMessage { b, _ := json.Marshal(value); return b }
	if remove {
		handlers = slices.Delete(handlers, draft.index, draft.index+1)
	} else {
		if strings.TrimSpace(draft.command) == "" {
			return nil, errors.New("请输入执行命令")
		}
		record := make(hookRecord)
		if draft.group >= 0 {
			record = handlers[draft.index]
		}
		record["type"] = encode("command")
		record["command"] = encode(draft.command)
		delete(record, "statusMessage")
		if draft.status != "" {
			record["statusMessage"] = encode(draft.status)
		}
		delete(record, "timeout")
		if draft.timeout != "" {
			timeout, err := strconv.Atoi(strings.TrimSpace(draft.timeout))
			if err != nil || timeout <= 0 {
				return nil, errors.New("超时秒数应为正整数")
			}
			record["timeout"] = encode(timeout)
		}
		if draft.group < 0 {
			if draft.matcher != "" {
				group["matcher"] = encode(draft.matcher)
			}
			handlers = append(handlers, record)
		}
	}
	switch {
	case draft.group < 0:
		group["hooks"] = encode(handlers)
		groups = append(groups, group)
	case len(handlers) == 0:
		groups = slices.Delete(groups, draft.group, draft.group+1)
	default:
		group["hooks"] = encode(handlers)
	}
	if len(groups) == 0 {
		delete(doc.events, draft.event)
	} else {
		doc.events[draft.event] = groups
	}
	doc.fields["hooks"] = encode(doc.events)
	data, err := json.MarshalIndent(doc.fields, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writeHookDraft(path string, expected []byte, draft hookDraft, remove bool) error {
	data, err := hookDraftData(path, expected, draft, remove)
	if err != nil {
		return err
	}
	return writeHookFile(path, expected, data)
}

func writeHookFile(path string, expected, data []byte) error {
	return writeSettingsFile(path, expected, data, "钩子配置")
}

// Write beside the target and reject edits made since the form opened.
func writeSettingsFile(path string, expected, data []byte, label string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if info, statErr := os.Lstat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return errors.New(label + "不是普通文件")
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	_, err = temp.Write(data)
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	latest, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !bytes.Equal(latest, expected) {
		return errors.New(label + "已更改，请刷新后重试")
	}
	return os.Rename(temp.Name(), path)
}

// Hook state keys contain positional indices; compacting arrays must move their state too.
func remapDeletedHookState(state map[string]json.RawMessage, doc hookDocument, draft hookDraft) (map[string]json.RawMessage, bool) {
	result := maps.Clone(state)
	moved := make(map[string]json.RawMessage)
	changed := false
	path, err := filepath.EvalSymlinks(doc.path)
	if err != nil {
		path = filepath.Clean(doc.path)
	}
	groups := doc.events[draft.event]
	for key, value := range state {
		parts := strings.Split(key, ":")
		n := len(parts)
		if n < 4 || !strings.EqualFold(strings.ReplaceAll(parts[n-3], "_", ""), draft.event) {
			continue
		}
		source := strings.Join(parts[:n-3], ":")
		if canonical, err := filepath.EvalSymlinks(source); err == nil {
			source = canonical
		}
		if filepath.Clean(source) != path {
			continue
		}
		group, ge := strconv.Atoi(parts[n-2])
		index, ie := strconv.Atoi(parts[n-1])
		if ge != nil || ie != nil || group < 0 || index < 0 {
			continue
		}
		delete(result, key)
		if group >= len(groups) || index >= len(doc.handlers(draft.event, group)) || group == draft.group && index == draft.index {
			changed = true
			continue
		}
		if len(doc.handlers(draft.event, draft.group)) == 1 {
			if group > draft.group {
				group--
			}
		} else if group == draft.group && index > draft.index {
			index--
		}
		parts[n-2], parts[n-1] = strconv.Itoa(group), strconv.Itoa(index)
		newKey := strings.Join(parts, ":")
		moved[newKey] = value
		changed = changed || newKey != key
	}
	maps.Copy(result, moved)
	return result, changed
}

func deleteHookDraft(ctx context.Context, cli *codex.Client, root, path string, expected []byte, draft hookDraft) (err error) {
	data, err := hookDraftData(path, expected, draft, true)
	if err != nil {
		return err
	}
	if cli == nil {
		return errors.New("Codex 尚未连接，无法安全迁移钩子状态")
	}
	var config struct {
		Layers []struct {
			Name    struct{ File string }
			Version string
			Config  struct {
				Hooks struct{ State map[string]json.RawMessage }
			}
		}
	}
	if err := cli.Call(ctx, "config/read", map[string]any{"cwd": root, "includeLayers": true}, &config); err != nil {
		return err
	}
	if err := writeHookFile(path, expected, data); err != nil {
		return err
	}
	type savedLayer struct {
		path, version string
		state         map[string]json.RawMessage
	}
	var saved []savedLayer
	put := func(ctx context.Context, path, version string, state map[string]json.RawMessage) (string, error) {
		var result struct{ Version string }
		err := cli.Call(ctx, "config/batchWrite", map[string]any{
			"filePath": path, "expectedVersion": version, "reloadUserConfig": true,
			"edits": []map[string]any{{"keyPath": "hooks.state", "value": state, "mergeStrategy": "replace"}},
		}, &result)
		return result.Version, err
	}
	defer func() {
		if err == nil {
			return
		}
		// Roll back only our writes; never overwrite concurrent external edits.
		err = errors.Join(err, writeHookFile(path, data, expected))
		rollback, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for i := len(saved) - 1; i >= 0; i-- {
			layer := saved[i]
			_, restoreErr := put(rollback, layer.path, layer.version, layer.state)
			err = errors.Join(err, restoreErr)
		}
	}()
	doc := hookDocument{path: path, events: make(map[string][]hookRecord)}
	// Use the original document because it contains the pre-deletion indices.
	var fields hookRecord
	_ = json.Unmarshal(expected, &fields)
	_ = json.Unmarshal(fields["hooks"], &doc.events)
	for _, layer := range config.Layers {
		state, changed := remapDeletedHookState(layer.Config.Hooks.State, doc, draft)
		if !changed {
			continue
		}
		if layer.Name.File == "" || layer.Version == "" {
			return errors.New("钩子状态来自不可编辑的配置，无法安全删除")
		}
		version, writeErr := put(ctx, layer.Name.File, layer.Version, state)
		if writeErr != nil {
			return writeErr
		}
		saved = append(saved, savedLayer{layer.Name.File, version, layer.Config.Hooks.State})
	}
	return nil
}
