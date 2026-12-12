package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestScriptPanelDragResize(t *testing.T) {
	a, tt := mountWithProject(t)
	defer a.Close()
	a.openID.Set("p-test")
	tt.Frame()

	r, ok := tt.Find("拖动调整台词面板宽度")
	if !ok {
		t.Fatal("resize handle not found")
	}
	// 没手动调过宽度时按窗口宽的 50% 显示（测试窗口 1240 → 620）。
	before := a.scriptPanelW.Peek()
	if before != 0 {
		t.Fatalf("unset width signal = %v, want 0 (auto)", before)
	}
	before = 1240 * scriptPanelDefaultRatio

	// 手柄在面板左缘：往左拖 100px，面板变宽 100px。
	from := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Drag(from, ui.Point{X: from.X - 100, Y: from.Y})
	got := a.scriptPanelW.Peek()
	if got < before+90 || got > before+110 {
		t.Fatalf("width after drag left = %v, want about %v", got, before+100)
	}

	// 关键回归：宽度样式必须真的跟着信号重算（样式函数要用被追踪的读取）。
	// 拖宽 100px 后手柄（面板左缘）的渲染位置也要左移约 100px。
	r2, ok := tt.Find("拖动调整台词面板宽度")
	if !ok {
		t.Fatal("resize handle not found after drag")
	}
	if moved := r.X - r2.X; moved < 90 || moved > 110 {
		t.Fatalf("handle rendered position moved %v, want about 100 (style not reactive?)", moved)
	}

	// 再往右拖 500px：撞到下限后不再变窄。
	r, ok = tt.Find("拖动调整台词面板宽度")
	if !ok {
		t.Fatal("resize handle not found after widen")
	}
	from = ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Drag(from, ui.Point{X: from.X + 500, Y: from.Y})
	narrow := a.scriptPanelW.Peek()
	if narrow != scriptPanelMinW {
		t.Fatalf("width should clamp to %v, got %v", scriptPanelMinW, narrow)
	}

	// 再往左拖很远：上限是窗口宽的 60%（1240 × 0.6 = 744）。
	r, ok = tt.Find("拖动调整台词面板宽度")
	if !ok {
		t.Fatal("resize handle not found after clamp")
	}
	from = ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Drag(from, ui.Point{X: from.X - 800, Y: from.Y})
	if wide := a.scriptPanelW.Peek(); wide != 1240*scriptPanelMaxRatio {
		t.Fatalf("width after huge drag = %v, want %v", wide, 1240*scriptPanelMaxRatio)
	}
}

func TestScriptPanelWidthRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.scriptPanelW.Set(560)
	a.saveScriptPanelW()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := reopened.scriptPanelW.Peek(); got != 560 {
		t.Fatalf("panel width after restart = %v, want 560", got)
	}
}

func TestClampScriptPanelW(t *testing.T) {
	if clamped := clampScriptPanelW(9999, 10000); clamped != 9999 {
		t.Fatalf("clamp(9999, 10000) = %v, want 9999", clamped)
	}
	if clamped := clampScriptPanelW(9999, 500); clamped != 500 {
		t.Fatalf("clamp(9999, 500) = %v, want 500", clamped)
	}
	if clamped := clampScriptPanelW(10, 10000); clamped != scriptPanelMinW {
		t.Fatalf("clamp(10, 10000) = %v, want %v", clamped, scriptPanelMinW)
	}
	if clamped := clampScriptPanelW(400, 10000); clamped != 400 {
		t.Fatalf("clamp(400, 10000) = %v, want 400", clamped)
	}
	// 上限比最小宽还小的时候按最小宽算。
	if clamped := clampScriptPanelW(400, 100); clamped != scriptPanelMinW {
		t.Fatalf("clamp(400, 100) = %v, want %v", clamped, scriptPanelMinW)
	}
}
