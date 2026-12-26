package agent

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRightPanelMotion(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	a, tt, _ := treeApp(t)
	position := func(label string) float32 {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r.X
	}
	rail := position("终端  ⌃`")
	left := position("面板操作")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(shortcutLabel("资源管理器  ⌘B"))
	tt.Advance(90 * time.Millisecond)
	mid := position("面板操作")
	if mid <= left || mid >= left+a.panelW || position("终端  ⌃`") != rail {
		t.Fatalf("closing panel %v -> %v, rail %v", left, mid, rail)
	}
	click(shortcutLabel("资源管理器  ⌘B"))
	if x := position("面板操作"); x < mid-4 || x > mid+4 {
		t.Fatalf("reversal jumped %v -> %v", mid, x)
	}
	tt.Advance(250 * time.Millisecond)
	if x := position("面板操作"); x != left {
		t.Fatalf("unexpected open position %v", x)
	}
	tt.Key(primaryModifier()|ui.Shift, ui.KeyF)
	tt.Advance(40 * time.Millisecond)
	if v := a.panelSwap.Peek(); v <= 0 || v >= 1 {
		t.Fatalf("no switch animation: %v", v)
	}
	tt.Type("a")
	tt.Advance(150 * time.Millisecond)
	tt.Type("b")
	if a.findQuery != "ab" || position("面板操作") != left {
		t.Fatal("tool switch moved panel or lost input")
	}
	click(shortcutLabel("搜索  ⇧⌘F"))
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("面板操作"); ok {
		t.Fatal("closed panel still mounted")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	click(shortcutLabel("搜索  ⇧⌘F"))
	if position("面板操作") != left || a.panelOpen.Peek() != 1 {
		t.Fatal("ignored reduced motion")
	}
}

func TestPanelToggleAlignedWithRail(t *testing.T) {
	t.Setenv("YAHA_CODE_STATE", filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(flushState)
	_, tt, _ := treeApp(t)
	centerOf := func(label string) ui.Point {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r.Center()
	}
	want := ui.Point{X: centerOf(shortcutLabel("资源管理器  ⌘B")).X, Y: centerOf("收起侧栏").Y}
	for _, label := range []string{"收起面板", "展开面板"} {
		if got := centerOf(label); got != want {
			t.Fatalf("%s at %v, want %v", label, got, want)
		}
		pick(t, tt, label)
		tt.Advance(250 * time.Millisecond)
	}
}
