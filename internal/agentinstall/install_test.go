package agentinstall

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"my-codex/internal/agentapi"
)

func TestVersions(t *testing.T) {
	for input, want := range map[string]string{"codex-cli 0.180.0-alpha.5.1": "0.180.0-alpha.5.1", "2.1.358 (Claude Code)": "2.1.358", "v0.3.0-rc.4": "0.3.0-rc.4", "unknown": ""} {
		if got := version(input); got != want {
			t.Fatalf("%s: %q", input, got)
		}
	}
	if !Newer("0.3.0-rc.10", "0.3.0-rc.4") || !Newer("1.0.0", "1.0.0-rc.4") || Newer("0.9.0", "0.10.0") || Newer("1.0.0", "1.0.0") || Newer("1.0.0", "") {
		t.Fatal("incorrect version ordering")
	}
}

func privateHome(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX npm launcher")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("DSH_PATH", "")
	return dir
}
func TestInstallAndRollback(t *testing.T) {
	dir := privateHome(t)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("NVM_DIR", dir)
	write := func(name, script string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("node", "echo v99.0.0")
	write("npm", `case "$1" in
 prefix) echo "$HOME/global" ;;
 view) echo 1.2.3 ;;
 install)
  if [ "$2" = -g ]; then
    case "$MODE" in
    denied) echo "npm error code EACCES" >&2; exit 1 ;;
    network) echo "npm error code ENOTFOUND" >&2; exit 1 ;;
    esac
    mkdir -p "$HOME/global/bin"
    printf '#!/bin/sh\necho 1.2.3\n' > "$HOME/global/bin/dsh"
    chmod +x "$HOME/global/bin/dsh"
    exit 0
  fi
  [ "$2" = --prefix ] || exit 1
  mkdir -p "$3/node_modules/.bin"
  printf '#!/bin/sh\necho 1.2.3\n' > "$3/node_modules/.bin/dsh"
  chmod +x "$3/node_modules/.bin/dsh" ;;
 *) exit 1 ;;
 esac`)
	k := agentapi.KindDeepSeek
	ctx := context.Background()
	t.Setenv("MODE", "network")
	if _, _, err := Install(ctx, k, "", ""); err == nil || Path(k) != "" {
		t.Fatal("network error should not trigger private install")
	}
	t.Setenv("MODE", "global")
	shared, v, err := Install(ctx, k, "", "")
	if err != nil || shared != filepath.Join(dir, "global/bin/dsh") || Path(k) != shared || v != "1.2.3" {
		t.Fatal(shared, v, err)
	}
	t.Setenv("MODE", "denied")
	path, v, err := Install(ctx, k, "", "")
	if err != nil || path == shared || path == "" || v != "1.2.3" || Path(k) != path {
		t.Fatal(path, v, err)
	}
	t.Run("private npm paths without shell PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		entry, node, err := NPMPaths(k, path)
		want, e := filepath.EvalSymlinks(filepath.Join(filepath.Dir(path), "node_modules", ".bin", "dsh"))
		if err != nil || e != nil || entry != want || node != filepath.Join(filepath.Dir(path), "runtime", "node") {
			t.Fatalf("private launcher resolved to %q, %q: %v, %v", entry, node, err, e)
		}
	})
	current, available, err := Check(ctx, k, path)
	if err != nil || current != v || available != v {
		t.Fatal(current, available, err)
	}
	if _, _, err = Install(ctx, k, "1.3.0", path); err == nil || Path(k) != path {
		t.Fatal("bad update replaced the working CLI")
	}
	t.Setenv("DSH_PATH", "/explicit/dsh")
	if Path(k) != "" {
		t.Fatal("overrode explicit path")
	}
}

func TestLiveInstall(t *testing.T) {
	if os.Getenv("YAHA_TEST_NPM_INSTALL") != "1" {
		t.Skip("opt in to temporary DSH installation")
	}
	home := privateHome(t)
	prefix := filepath.Join(home, "global")
	t.Setenv("npm_config_prefix", prefix)
	bin, e := findNPM(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if got, e := npm(context.Background(), bin, home, "prefix", "-g", "--loglevel=error"); e != nil || got != prefix {
		t.Fatalf("expected isolated prefix, got %q %v", got, e)
	}
	t.Setenv("PATH", filepath.Join(prefix, "bin")+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	k := agentapi.KindDeepSeek
	path, v, err := Install(ctx, k, "", "")
	if err != nil {
		t.Fatal(err)
	}
	current, available, err := Check(ctx, k, path)
	if err != nil || current != v || available != v || Path(k) != path {
		t.Fatal(current, available, err)
	}
	if terminal, err := exec.LookPath("dsh"); err != nil || terminal != path {
		t.Fatal(terminal, err)
	}
	t.Log("verified dsh", v)
}

func TestBundledCodex(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex")
	if err := os.MkdirAll(filepath.Dir(bundle), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundle, []byte("#!/bin/sh\nexit 1"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "codex")
	if err := os.Symlink(bundle, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bundle, link} {
		if cur, latest, err := Check(context.Background(), agentapi.KindCodex, path); err != nil || latest != "" || cur != "" {
			t.Fatal("checked bundled Codex")
		}
		if !BundledCodex(agentapi.KindCodex, path) || PreferSaved(agentapi.KindCodex, path, "saved") {
			t.Fatal(path)
		}
	}
	if BundledCodex(agentapi.KindCodex, "/usr/local/bin/codex") || BundledCodex(agentapi.KindClaude, link) {
		t.Fatal("wrong engine")
	}
}
