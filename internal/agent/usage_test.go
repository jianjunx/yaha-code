package agent

import (
	"encoding/json"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"my-codex/internal/agentapi"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/workspace"
)

func TestUsageRingMatchesRemainingAllowance(t *testing.T) {
	a := New()
	design.SetMode(false)
	counts := []int{}
	preview := image.NewRGBA(image.Rect(0, 0, 360, 120))
	for index, used := range []float64{0, 50, 100} {
		a.usage = codex.RateLimits{Primary: &codex.RateWindow{UsedPercent: used}}
		img := ui.Render(func() {
			c := ui.Current()
			c.SetTheme(design.Theme())
			ui.Box().Style(s.Width(30), s.Height(30), s.Background(design.Surface)).Children(func() { a.usageButton() })
		}, 30, 30, 4)
		count := 0
		for y := 0; y < 120; y++ {
			for x := 0; x < 120; x++ {
				radius := math.Hypot(float64(x)+.5-60, float64(y)+.5-60) / 4
				red, green, blue, _ := img.At(x, y).RGBA()
				if radius > 6 && radius < 10 && red < 170*257 && green < 170*257 && blue < 170*257 {
					count++
				}
			}
		}
		counts = append(counts, count)
		draw.Draw(preview, image.Rect(index*120, 0, (index+1)*120, 120), img, image.Point{}, draw.Src)
	}
	if counts[0] == 0 || counts[2] != 0 || float64(counts[1])/float64(counts[0]) < .44 || float64(counts[1])/float64(counts[0]) > .56 {
		t.Fatalf("full, half and empty rings do not match remaining allowance: %v", counts)
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		file, err := os.Create(filepath.Join(dir, "usage-rings.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := pngEncode(file, preview); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		limits codex.RateLimits
		want   float64
	}{
		{codex.RateLimits{}, -1},
		{codex.RateLimits{Primary: &codex.RateWindow{UsedPercent: -20}}, 100},
		{codex.RateLimits{Secondary: &codex.RateWindow{UsedPercent: 120}}, 0},
		{codex.RateLimits{Primary: &codex.RateWindow{UsedPercent: 10}, Secondary: &codex.RateWindow{UsedPercent: 70}}, 30},
	} {
		if got := usageRemaining(check.limits); got != check.want {
			t.Fatalf("remaining = %v, want %v", got, check.want)
		}
	}
}

func TestComposerBranchAndRailUsage(t *testing.T) {
	t.Setenv("MYCODEX_STATE", filepath.Join(t.TempDir(), "state.json"))
	a := New()
	a.cwd = t.TempDir()
	a.conn = ConnReady
	a.themeMode = "light"
	a.account = codex.Account{Email: "hidden@example.com", PlanType: "pro"}
	a.gitWorkdir = a.cwd
	a.git = workspace.Status{Repo: true, Root: a.cwd, Branch: "feature/v0.0.3"}
	a.branches = []string{"main", "feature/v0.0.3"}
	a.remotes = []string{"origin/experiment"}
	a.usage = codex.RateLimits{Primary: &codex.RateWindow{UsedPercent: 28, WindowDur: 300, ResetsAt: 1800000000}, Secondary: &codex.RateWindow{UsedPercent: 41, WindowDur: 10080}}
	tt := ui.NewTester(a.view, 1180, 820)
	if tt.HasText(a.account.Email) {
		t.Fatal("sidebar still shows account")
	}
	attach, _ := tt.Find("添加文件或图片")
	branch, ok := tt.Find("选择任务分支")
	permission, _ := tt.Find("权限模式")
	if !ok || branch.X < attach.X+attach.W || branch.X+branch.W > permission.X+1 || branch.Y < attach.Y-2 || branch.Y > attach.Y+2 {
		t.Fatalf("branch is not directly after attach: attach=%+v branch=%+v permission=%+v", attach, branch, permission)
	}
	if err := tt.Click("选择任务分支"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("main") || !tt.HasText("origin/experiment") {
		t.Fatal("branch menu is missing local or remote branches")
	}
	tt.Key(0, ui.KeyEscape)
	terminal, _ := tt.Find("终端  ⌃`")
	usage, ok := tt.Find("Codex 用量")
	settings, found := tt.Find("设置  ⌘,")
	if !ok || !found || terminal.Y+terminal.H > usage.Y || usage.Y+usage.H > settings.Y {
		t.Fatal("rail actions must be terminal, usage, settings")
	}
	if err := tt.Click("Codex 用量"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"5 小时额度", "剩余 72%", "7 天额度", "剩余 59%"} {
		if !tt.HasText(text) {
			t.Fatalf("usage popover missing %q: %v", text, tt.Texts())
		}
	}
	if dir := os.Getenv("MYCODEX_RENDER"); dir != "" {
		file, err := os.Create(filepath.Join(dir, "usage-rail.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := pngEncode(file, ui.Render(a.view, 1180, 820, 2)); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("设置  ⌘,"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen {
		t.Fatal("rail settings button did not open settings")
	}
}

func TestUsageNotificationKeepsOtherWindow(t *testing.T) {
	a := New()
	a.usage.Secondary = &codex.RateWindow{UsedPercent: 41, WindowDur: 10080}
	a.onNotify("account/rateLimits/updated", json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":33,"windowDurationMins":300}}}`))
	if a.usage.Primary == nil || a.usage.Primary.UsedPercent != 33 || a.usage.Secondary == nil || a.usage.Secondary.UsedPercent != 41 {
		t.Fatalf("sparse update lost usage: %+v", a.usage)
	}
}

func TestEngineReadyRefreshesCodexUsage(t *testing.T) {
	for _, kind := range []agentapi.Kind{agentapi.KindCodex, agentapi.KindClaude} {
		a := New()
		a.conn, a.agent, a.cli = ConnReady, kind, stubEngine{kind: kind}
		a.applyEngineInfo(kind, nil, codex.Account{}, true, codex.Config{})
		// Without a window, the asynchronous completion cannot clear usageBusy.
		if a.usageBusy != (kind == agentapi.KindCodex) || a.usageOpen {
			t.Fatalf("%s: busy=%v open=%v", kind, a.usageBusy, a.usageOpen)
		}
	}
}
