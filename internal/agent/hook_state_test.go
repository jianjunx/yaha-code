package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"my-codex/internal/codex"
)

func TestDeletedHookStateMovesWithHandlerAndGroup(t *testing.T) {
	for _, wholeGroup := range []bool{false, true} {
		t.Run(fmt.Sprint(wholeGroup), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hooks.json")
			handlers := `[{"type":"command","command":"first"},{"type":"command","command":"second"}]`
			if wholeGroup {
				handlers = `[{"type":"command","command":"first"}]`
			}
			data := []byte(`{"hooks":{"PreToolUse":[{"hooks":` + handlers + `},{"hooks":[{"type":"command","command":"third"}]}]}}`)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			key := func(group, index int) string { return fmt.Sprintf("%s:pre_tool_use:%d:%d", path, group, index) }
			state := map[string]json.RawMessage{
				key(0, 0):        json.RawMessage(`{"enabled":true,"trusted_hash":"first"}`),
				key(1, 0):        json.RawMessage(`{"enabled":false,"trusted_hash":"third","trusted_content_hash":"content"}`),
				"other:stop:0:0": json.RawMessage(`{"enabled":false}`),
			}
			if !wholeGroup {
				state[key(0, 1)] = json.RawMessage(`{"enabled":false,"trusted_hash":"second"}`)
			}
			original := make(map[string]json.RawMessage)
			for k, v := range state {
				original[k] = v
			}
			result, changed := remapDeletedHookState(state, readHookDocument(path), hookDraft{event: "PreToolUse", group: 0, index: 0})
			want := map[string]json.RawMessage{"other:stop:0:0": state["other:stop:0:0"]}
			if wholeGroup {
				want[key(0, 0)] = state[key(1, 0)]
			} else {
				want[key(0, 0)] = state[key(0, 1)]
				want[key(1, 0)] = state[key(1, 0)]
			}
			if !changed || !reflect.DeepEqual(result, want) || !reflect.DeepEqual(state, original) {
				t.Fatalf("incorrect migration: %s", result)
			}
		})
	}
}

// Uses an isolated local app-server, without starting a model turn or executing hooks.
func TestLiveHookDeletionPreservesDisabledState(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_HOOKS") != "1" {
		t.Skip("set MYCODEX_REAL_HOOKS=1 to check the installed app-server")
	}
	for _, wholeGroup := range []bool{false, true} {
		t.Run(fmt.Sprint(wholeGroup), func(t *testing.T) {
			home := t.TempDir()
			root := t.TempDir()
			path := filepath.Join(home, "hooks.json")
			handlers := `[{"hooks":[{"type":"command","command":"echo first"},{"type":"command","command":"echo second"}]}]`
			if wholeGroup {
				handlers = `[{"hooks":[{"type":"command","command":"echo first"}]},{"hooks":[{"type":"command","command":"echo second"}]}]`
			}
			original := []byte(`{"hooks":{"Stop":` + handlers + `}}`)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			cli, err := codex.Start(codex.Options{Dir: root, Env: []string{"CODEX_HOME=" + home}})
			if err != nil {
				t.Fatal(err)
			}
			defer cli.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, err := cli.Initialize(ctx, codex.ClientInfo{Name: "hook-regression"}); err != nil {
				t.Fatal(err)
			}
			read := func() []hookEntry {
				t.Helper()
				var res struct{ Data []struct{ Hooks []hookEntry } }
				if err := cli.Call(ctx, "hooks/list", map[string]any{"cwds": []string{root}}, &res); err != nil {
					t.Fatal(err)
				}
				return res.Data[0].Hooks
			}
			hooks := read()
			if len(hooks) != 2 {
				t.Fatalf("expected two hooks: %+v", hooks)
			}
			trusted, err := hooks[1].enabledState(true)
			if err != nil {
				t.Fatal(err)
			}
			trusted["enabled"] = false
			if err := writeSettings(ctx, cli, "hooks.state", map[string]any{hooks[1].Key: trusted}, "upsert", "", ""); err != nil {
				t.Fatal(err)
			}
			if err := deleteHookDraft(ctx, cli, root, path, original, hookDraft{event: "Stop", group: 0, index: 0}); err != nil {
				t.Fatal(err)
			}
			hooks = read()
			if len(hooks) != 1 || hooks[0].Enabled || hooks[0].TrustStatus != "trusted" {
				t.Fatalf("disabled hook was enabled by deletion: %+v", hooks)
			}
			var cfg struct {
				Config struct {
					Hooks struct{ State map[string]map[string]any }
				}
			}
			if err := cli.Call(ctx, "config/read", map[string]any{"cwd": root}, &cfg); err != nil {
				t.Fatal(err)
			}
			if len(cfg.Config.Hooks.State) != 1 || cfg.Config.Hooks.State[hooks[0].Key]["trusted_hash"] != trusted["trusted_hash"] {
				t.Fatalf("stale or lost state: %+v", cfg.Config.Hooks.State)
			}
		})
	}
}

func TestLiveHookDeletionRollsBackWhenStateWriteFails(t *testing.T) {
	if os.Getenv("MYCODEX_REAL_HOOKS") != "1" {
		t.Skip("set MYCODEX_REAL_HOOKS=1 to check the installed app-server")
	}
	home, root := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, ".codex")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hooks.json")
	original := []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo first"},{"type":"command","command":"echo second"}]}]}}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	cli, err := codex.Start(codex.Options{Dir: root, Env: []string{"CODEX_HOME=" + home}})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := cli.Initialize(ctx, codex.ClientInfo{Name: "hook-rollback"}); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	key := canonical + ":stop:0:1"
	if err := writeSettings(ctx, cli, "hooks.state", map[string]any{key: map[string]any{"enabled": false}}, "upsert", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(home, 0700)
	if err := deleteHookDraft(ctx, cli, root, path, original, hookDraft{event: "Stop", group: 0, index: 0}); err == nil {
		t.Fatal("deletion succeeded despite unwritable state config")
	}
	restored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != string(original) {
		t.Fatalf("hook deletion was not rolled back: %s", restored)
	}
	var cfg struct {
		Config struct {
			Hooks struct{ State map[string]map[string]any }
		}
	}
	if err := cli.Call(ctx, "config/read", map[string]any{"cwd": root}, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Config.Hooks.State) != 1 || cfg.Config.Hooks.State[key]["enabled"] != false {
		t.Fatalf("state was changed by failed deletion: %+v", cfg.Config.Hooks.State)
	}
}
