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

func TestMixTakesSpeedsLongTakeIntoSlot(t *testing.T) {
	dir := t.TempDir()
	// 第一句 1.5s，槽位只有 1s：需要 1.5 倍速，超出 1.15 上限——
	// 加速到上限后剩余部分截断淡出，绝不能压到第二句开头。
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
	// 第一句的槽位在 1s 处结束：句间空隙必须安静（原先尾巴会叠到第二句上）。
	if p := peak(36000, 47800); p > 0.01 {
		t.Fatalf("first take must not bleed into the next slot, peak = %v", p)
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
	// 压缩后句子末尾（1s 槽位末端，减去 12ms 淡出）仍有声音：整句都在。
	if p := peak(23200, 23850); p < 0.3 {
		t.Fatalf("sped sentence should fill its slot to the end, peak near 1.0s = %v", p)
	}
	// 两句频率相同：若第一句渗漏进第二句的槽位，幅度会叠到 ~0.5+；
	// 只有第二句（0.25）在，幅度应明显更低。
	if p := peak(24500, 35500); p > 0.35 {
		t.Fatalf("first take must not bleed into the next slot, peak = %v", p)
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
	if err := New().MixTakes([]TakeClip{{Path: take, Start: 0}}, 1, out); err != nil {
		t.Fatal(err)
	}
	samples, _, err := New().decodeMono(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := float64(len(samples)) / 24000; math.Abs(got-1) > 0.01 {
		t.Fatalf("track length = %vs, want ~1", got)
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
