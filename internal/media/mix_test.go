package media

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/audio"
)

func makeSineWAV(t *testing.T, rate int, seconds float64, amp float32) []byte {
	t.Helper()
	n := int(float64(rate) * seconds)
	samples := make([]float32, n)
	for i := range samples {
		samples[i] = amp * float32(math.Sin(2*math.Pi*220*float64(i)/float64(rate)))
	}
	var buf bytes.Buffer
	if err := audio.NewSound(rate, 1, samples).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMixTakesPlacesClipsOnOneTrack(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.wav")
	b := filepath.Join(dir, "b.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(a, makeSineWAV(t, 24000, 1, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, makeSineWAV(t, 24000, 1, 0.25), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := New().MixTakes([]TakeClip{
		{Path: a, Start: 0},
		{Path: b, Start: 2},
	}, 3, out); err != nil {
		t.Fatal(err)
	}

	samples, rate, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 24000 {
		t.Fatalf("rate = %d, want 24000", rate)
	}
	// 3 秒音轨：0-1s 有第一段，1-2s 静音，2-3s 有第二段。
	peak := func(from, to int) float32 {
		m := float32(0)
		for _, v := range samples[from:to] {
			if f := math.Abs(float64(v)); f > float64(m) {
				m = float32(f)
			}
		}
		return m
	}
	if p := peak(0, 24000); p < 0.4 {
		t.Fatalf("first clip region peak = %v", p)
	}
	if p := peak(24000, 48000); p > 0.01 {
		t.Fatalf("gap region should be silent, peak = %v", p)
	}
	if p := peak(48000, len(samples)); p < 0.2 {
		t.Fatalf("second clip region peak = %v", p)
	}
}

func TestMixTakesPreservesLongTakeAndAllowsOverlap(t *testing.T) {
	dir := t.TempDir()
	// 第一句 1.5s，第二句在 1s 开始：第一句必须完整保留，允许时间轴明确的重叠。
	first := filepath.Join(dir, "first.wav")
	next := filepath.Join(dir, "next.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(first, makeSineWAV(t, 24000, 1.5, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(next, makeSineWAV(t, 24000, 0.5, 0.25), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New().MixTakes([]TakeClip{
		{Path: first, Start: 0},
		{Path: next, Start: 1},
	}, 2, out); err != nil {
		t.Fatal(err)
	}
	samples, _, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	peak := func(from, to int) float32 {
		m := float32(0)
		for _, v := range samples[from:to] {
			if f := math.Abs(float64(v)); f > float64(m) {
				m = float32(f)
			}
		}
		return m
	}
	// 第二句按时开始（1s 处）。
	if p := peak(24500, 35500); p < 0.2 {
		t.Fatalf("second take region peak = %v", p)
	}
	// 1.2s 处仍应听到第一句尾部与第二句的混合，不能被槽位逻辑截断。
	if p := peak(28800, 30000); p < 0.3 {
		t.Fatalf("first take tail should remain present in overlap, peak = %v", p)
	}
}

func TestMixTakesLightSpeedKeepsSentenceWhole(t *testing.T) {
	dir := t.TempDir()
	// 第一句 1.1s，槽位 1s：只需 1.1 倍速（≤1.15 上限）——句子完整说完，
	// 结尾正好在下一句开始前，既不截断也不重叠。
	first := filepath.Join(dir, "first.wav")
	next := filepath.Join(dir, "next.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(first, makeSineWAV(t, 24000, 1.1, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(next, makeSineWAV(t, 24000, 0.5, 0.25), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New().MixTakes([]TakeClip{
		{Path: first, Start: 0},
		{Path: next, Start: 1},
	}, 2, out); err != nil {
		t.Fatal(err)
	}
	samples, _, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	peak := func(from, to int) float32 {
		m := float32(0)
		for _, v := range samples[from:to] {
			if f := math.Abs(float64(v)); f > float64(m) {
				m = float32(f)
			}
		}
		return m
	}
	// 不应为填满槽位而变速；第一句 1.1s 原速结束，第二句从 1s 开始叠加。
	if p := peak(26200, 26300); p < 0.3 {
		t.Fatalf("first take should continue after next clip starts, peak = %v", p)
	}
}

func TestMixTakesLastSentenceCanSpillToTrackEnd(t *testing.T) {
	dir := t.TempDir()
	// 只有最后一句比它的槽位（到音轨末尾）长：没有下一句要避让，
	// 但也不能超过音轨本身。
	take := filepath.Join(dir, "long.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(take, makeSineWAV(t, 24000, 1.5, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New().MixTakes([]TakeClip{{Path: take, Start: 0}}, 1, out); err == nil {
		t.Fatal("a take extending beyond the explicit track duration must fail, not be truncated")
	}
}

func makeSineWAVRaw(t *testing.T, rate int, seconds float64, amp float32, leadSilence float64) []byte {
	t.Helper()
	n := int(float64(rate) * seconds)
	lead := int(leadSilence * float64(rate))
	samples := make([]float32, n)
	for i := lead; i < n; i++ {
		samples[i] = amp * float32(math.Sin(2*math.Pi*220*float64(i)/float64(rate)))
	}
	var buf bytes.Buffer
	if err := audio.NewSound(rate, 1, samples).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMixTakesTrimsLeadSilence(t *testing.T) {
	dir := t.TempDir()
	// take 带 0.3s 句首静音：不裁的话配音会比原说话人晚出声 0.3s。
	take := filepath.Join(dir, "lead.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(take, makeSineWAVRaw(t, 24000, 1, 0.5, 0.3), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New().MixTakes([]TakeClip{{Path: take, Start: 0}}, 1, out); err != nil {
		t.Fatal(err)
	}
	samples, _, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	peak := func(from, to int) float32 {
		m := float32(0)
		for _, v := range samples[from:to] {
			if f := math.Abs(float64(v)); f > float64(m) {
				m = float32(f)
			}
		}
		return m
	}
	// 30ms 余量之后就该有声音了（原来这里还是静音，要等 0.3s）。
	if p := peak(1200, 7200); p < 0.3 {
		t.Fatalf("audio should start right after the 30ms keep window, peak = %v", p)
	}
	// 开头 1ms 内是淡入，接缝干净。
	if p := peak(0, 24); p > 0.1 {
		t.Fatalf("very start should fade in, peak = %v", p)
	}
}

func TestMixTakesResamplesAndFadesAtSlotEnd(t *testing.T) {
	dir := t.TempDir()
	// 第一段 24k 定基准采样率；第二段 48k 需重采样放进 1-2s 的槽位，
	// 长度按输出帧数换算，槽位截断处要淡出。
	first := filepath.Join(dir, "base.wav")
	take := filepath.Join(dir, "hi-rate.wav")
	out := filepath.Join(dir, "mix", "dubbed.wav")
	if err := os.WriteFile(first, makeSineWAV(t, 24000, 1, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(take, makeSineWAV(t, 48000, 1, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New().MixTakes([]TakeClip{
		{Path: first, Start: 0},
		{Path: take, Start: 1},
	}, 2, out); err != nil {
		t.Fatal(err)
	}
	samples, rate, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 24000 {
		t.Fatalf("rate = %d", rate)
	}
	peak := func(from, to int) float32 {
		m := float32(0)
		for _, v := range samples[from:to] {
			if f := math.Abs(float64(v)); f > float64(m) {
				m = float32(f)
			}
		}
		return m
	}
	// 第二段重采样后仍是 1 秒长，占 1-2s（正好到音轨末尾）。
	if p := peak(24500, 35500); p < 0.2 {
		t.Fatalf("second take region peak = %v", p)
	}
	// take 末端 12ms 淡出：最后 0.25ms 幅度应接近零。
	if p := peak(47994, 48000); p > 0.02 {
		t.Fatalf("take end should fade out, peak = %v", p)
	}
}
