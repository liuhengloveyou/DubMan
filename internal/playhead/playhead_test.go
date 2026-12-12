package playhead

import (
	"testing"
	"time"
)

func TestInterpolatesBetweenSamples(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(int64(2*time.Second), 1, start)

	got, ok := tr.At(start.Add(100 * time.Millisecond))
	if !ok || got != int64(2100*time.Millisecond) {
		t.Fatalf("at +100ms = %v ok=%v, want 2.1s", time.Duration(got), ok)
	}
	// 外推不能修改锚点：下一帧仍从同一次采样计算。
	got, ok = tr.At(start.Add(200 * time.Millisecond))
	if !ok || got != int64(2200*time.Millisecond) {
		t.Fatalf("at +200ms = %v ok=%v, want 2.2s", time.Duration(got), ok)
	}
}

func TestReanchorOnNewSample(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(0, 1, start)
	// 250ms 后收到新的真实位置（比外推值落后，播放器信号常见）。
	tr.Observe(int64(200*time.Millisecond), 1, start.Add(250*time.Millisecond))
	got, ok := tr.At(start.Add(300 * time.Millisecond))
	if !ok || got != int64(250*time.Millisecond) {
		t.Fatalf("after reanchor = %v ok=%v, want 250ms", time.Duration(got), ok)
	}
}

func TestStopsAtAnchorWhenClockLost(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(int64(1*time.Second), 1, start)

	got, ok := tr.At(start.Add(251 * time.Millisecond))
	if ok || got != int64(1*time.Second) {
		t.Fatalf("lost clock = %v ok=%v, want frozen at 1s with ok=false", time.Duration(got), ok)
	}
	if !tr.Lost() {
		t.Fatal("Lost flag not set")
	}
	// 新采样恢复外推。
	tr.Observe(int64(1250*time.Millisecond), 1, start.Add(250*time.Millisecond))
	got, ok = tr.At(start.Add(300 * time.Millisecond))
	if !ok || got != int64(1300*time.Millisecond) || tr.Lost() {
		t.Fatalf("recovery = %v ok=%v lost=%v", time.Duration(got), ok, tr.Lost())
	}
}

func TestRateChangeReanchor(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(0, 2, start)
	if got, _ := tr.At(start.Add(100 * time.Millisecond)); got != int64(200*time.Millisecond) {
		t.Fatalf("2x extrapolation = %v", time.Duration(got))
	}
	// 速率变化时必须重新锚定，避免把旧速率的位移算进去。
	tr.Observe(int64(200*time.Millisecond), 0.5, start.Add(100*time.Millisecond))
	got, ok := tr.At(start.Add(200 * time.Millisecond))
	if !ok || got != int64(250*time.Millisecond) {
		t.Fatalf("0.5x after rate change = %v ok=%v, want 250ms", time.Duration(got), ok)
	}
}

func TestResetOverridesExtrapolation(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(int64(10*time.Second), 1, start)
	// Seek 到 3s：旧的锚点与外推立即作废。
	tr.Reset(int64(3*time.Second), start.Add(50*time.Millisecond))
	got, ok := tr.At(start.Add(100 * time.Millisecond))
	if !ok || got != int64(3050*time.Millisecond) {
		t.Fatalf("after seek = %v ok=%v, want 3.05s", time.Duration(got), ok)
	}
}

func TestNoAnchor(t *testing.T) {
	tr := New(0)
	if got, ok := tr.At(time.Unix(100, 0)); ok || got != 0 {
		t.Fatalf("no anchor = %v ok=%v", got, ok)
	}
}

func TestClockGoesBackwards(t *testing.T) {
	tr := New(250 * time.Millisecond)
	start := time.Unix(100, 0)
	tr.Observe(int64(1*time.Second), 1, start)
	if got, ok := tr.At(start.Add(-10 * time.Millisecond)); ok || got != int64(time.Second) {
		t.Fatalf("backwards clock = %v ok=%v", time.Duration(got), ok)
	}
}
