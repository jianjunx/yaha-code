package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMissingEngineGuide(t *testing.T) {
	a := New()
	a.conn = ConnFailed
	a.engineMissing = true
	a.themeMode = "light"
	tt := ui.NewTester(a.mount(a.home), 1000, 820)
	for _, missing := range []bool{true, false, true} {
		a.engineMissing = missing
		a.errText = "连接失败"
		a.refresh()
		tt.Frame()
		tt.Frame()
		if tt.HasText("npm install -g @openai/codex") != missing {
			t.Fatalf("installation guide visibility does not match missing engine=%v", missing)
		}
		if missing && !tt.HasText("已安装，重新检测") {
			t.Fatal("installation guide is missing its retry action")
		}
		if !missing && !tt.HasText("连接失败") {
			t.Fatal("connection errors should retain their diagnostics")
		}
	}
	if dir := os.Getenv("MYCODEX_INSTALL_RENDER"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for _, theme := range []string{"light", "dark"} {
			a.themeMode = theme
			img := ui.Render(a.view, 1180, 820, 1)
			f, err := os.Create(filepath.Join(dir, "install-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = pngEncode(f, img)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
