package mixer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func cfgWithTracks(durationNS int64, tracks ...Track) Config {
	return Config{SampleRate: 48000, Channels: 2, DurationNS: durationNS, Tracks: tracks}
}

func TestBuildFilterPlanTwoOverlappingTracks(t *testing.T) {
	cfg := cfgWithTracks(5_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{Path: "/a.wav", StartNS: 0, EndNS: 2_000_000_000}}},
		Track{Enabled: true, Volume: 1, Inputs: []Input{{Path: "/b.wav", StartNS: 1_000_000_000, EndNS: 3_000_000_000}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.inputs) != 2 {
		t.Fatalf("inputs = %d, want 2", len(p.inputs))
	}
	// 片段被放到各自 StartNS：adelay 使用项目采样率下的 sample index。
	if !strings.Contains(p.filter, "aresample=48000,adelay=48000S:all=1") {
		t.Fatalf("missing adelay for second track: %s", p.filter)
	}
	// 真正混音用 amix 而非 amerge。
	if !strings.Contains(p.filter, "amix=inputs=2:normalize=0") {
		t.Fatalf("missing amix: %s", p.filter)
	}
	if strings.Contains(p.filter, "amerge") {
		t.Fatalf("must not use amerge: %s", p.filter)
	}
	// 输出用 apad + atrim 控制时长。
	if !strings.Contains(p.filter, "apad") || !strings.Contains(p.filter, "atrim=end=5") {
		t.Fatalf("missing duration control: %s", p.filter)
	}
}

func TestBuildFilterPlanSkipsDisabledAndMuted(t *testing.T) {
	cfg := cfgWithTracks(3_000_000_000,
		Track{Enabled: false, Inputs: []Input{{Path: "/off.wav", EndNS: 1_000_000_000}}},
		Track{Enabled: true, Muted: true, Inputs: []Input{{Path: "/muted.wav", EndNS: 1_000_000_000}}},
		Track{Enabled: true, Volume: 1, Inputs: []Input{
			{Path: "/muted-clip.wav", EndNS: 1_000_000_000, Muted: true},
			{Path: "/on.wav", EndNS: 1_000_000_000},
		}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.inputs) != 1 || p.inputs[0].path != "/on.wav" {
		t.Fatalf("unexpected inputs: %+v", p.inputs)
	}
}

func TestBuildFilterPlanSilenceWhenNoTracks(t *testing.T) {
	cfg := cfgWithTracks(4_000_000_000)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.inputs) != 1 || !p.inputs[0].lavfi {
		t.Fatalf("expected one lavfi source, got %+v", p.inputs)
	}
	if !strings.Contains(p.inputs[0].path, "anullsrc") {
		t.Fatalf("expected anullsrc: %s", p.inputs[0].path)
	}
	if !strings.Contains(p.filter, "atrim=end=4") {
		t.Fatalf("silence not trimmed to duration: %s", p.filter)
	}
}

func TestBuildFilterPlanUsesSourceIn(t *testing.T) {
	cfg := cfgWithTracks(3_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{
			Path: "/a.wav", StartNS: 1_000_000_000, EndNS: 2_500_000_000,
			SourceInNS: 750_000_000, Volume: 1,
		}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.filter, "atrim=start=0.75:end=2.25") {
		t.Fatalf("source in-point was not applied: %s", p.filter)
	}
	if !strings.Contains(p.filter, "adelay=48000S:all=1") {
		t.Fatalf("timeline start was not preserved: %s", p.filter)
	}
}

func TestBuildFilterPlanFadeAndVolume(t *testing.T) {
	cfg := cfgWithTracks(2_000_000_000,
		Track{Enabled: true, Volume: 0.5, Inputs: []Input{{
			Path: "/a.wav", EndNS: 2_000_000_000, Volume: 0.8,
			FadeInNS: 100_000_000, FadeOutNS: 200_000_000,
		}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// 0.5 * 0.8 = 0.4
	if !strings.Contains(p.filter, "volume=0.4") {
		t.Fatalf("missing combined volume: %s", p.filter)
	}
	if !strings.Contains(p.filter, "afade=t=in:st=0:d=0.1") {
		t.Fatalf("missing fade in: %s", p.filter)
	}
	if !strings.Contains(p.filter, "afade=t=out") {
		t.Fatalf("missing fade out: %s", p.filter)
	}
}

func TestBuildFilterPlanRejectsBadDuration(t *testing.T) {
	if _, err := buildFilterPlan(cfgWithTracks(0)); err == nil {
		t.Fatal("expected error for zero duration")
	}
}

func TestFFmpegBinaryMissing(t *testing.T) {
	f := NewFFmpeg(filepath.Join(t.TempDir(), "nowhere"))
	err := f.Render(context.Background(), cfgWithTracks(1_000_000_000), "out.wav", nil)
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}
}

// TestFFmpegRunsFakeBinary 用 shell 脚本冒充 ffmpeg：验证输入的素材路径、
// filter_complex 图与输出路径都传给了二进制，并产出结果文件。
func TestFFmpegRunsFakeBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本假二进制只在 unix 上可用")
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "a.wav")
	if err := os.WriteFile(audio, []byte("wavdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> " + strconv.Quote(logFile) + "\n" +
		"echo frame=1 time=00:00:01.00 >&2\n" +
		"for a in \"$@\"; do last=$a; done\n" +
		"touch \"$last\"\n"
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "ffmpeg")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "mix.wav")
	f := NewFFmpeg(binDir)
	cfg := cfgWithTracks(2_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{Path: audio, EndNS: 2_000_000_000}}},
	)
	var ratios []float64
	if err := f.Render(context.Background(), cfg, out, func(r float64) { ratios = append(ratios, r) }); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("output not produced: %v", err)
	}
	if len(ratios) != 1 || ratios[0] != 0.5 {
		t.Fatalf("progress = %v, want [0.5]", ratios)
	}
	data, _ := os.ReadFile(logFile)
	text := string(data)
	for _, want := range []string{audio, "filter_complex", "amix", "pcm_s16le", out + ".partial.wav"} {
		if !strings.Contains(text, want) {
			t.Errorf("ffmpeg args missing %q: %s", want, text)
		}
	}
}

func TestNSFloatKeepsNanosecondPrecision(t *testing.T) {
	for _, tc := range []struct {
		ns   int64
		want string
	}{
		{1, "0.000000001"},
		{123_456_789, "0.123456789"},
		{1_234_567_890, "1.23456789"},
		{2_000_000_000, "2"},
	} {
		if got := nsFloat(tc.ns); got != tc.want {
			t.Errorf("nsFloat(%d) = %q, want %q", tc.ns, got, tc.want)
		}
	}
}

func TestNSToSamplesRoundsWithoutMultiplicationOverflow(t *testing.T) {
	if got := nsToSamples(1_000_000_000, 48_000); got != 48_000 {
		t.Fatalf("one second = %d samples", got)
	}
	if got := nsToSamples(10_416_667, 48_000); got != 500 {
		t.Fatalf("half-millisecond = %d samples, want 500", got)
	}
	if got := nsToSamples(86_400_000_000_000, 48_000); got != 4_147_200_000 {
		t.Fatalf("one day = %d samples", got)
	}
}

func TestBuildFilterPlanAppliesPitchPreservingPlaybackRate(t *testing.T) {
	cfg := cfgWithTracks(3_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{
			Path: "/take.wav", StartNS: 1_000_000_000, EndNS: 3_000_000_000,
			SourceInNS: 500_000_000, SourceOutNS: 4_500_000_000, PlaybackRate: 2,
		}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.filter, "atrim=start=0.5:end=4.5") {
		t.Fatalf("mixer did not use exact source range: %s", p.filter)
	}
	if !strings.Contains(p.filter, "atempo=2") {
		t.Fatalf("mixer did not apply pitch-preserving 2x tempo: %s", p.filter)
	}
	if !strings.Contains(p.filter, "adelay=48000S:all=1") {
		t.Fatalf("timeline placement changed: %s", p.filter)
	}
}

func TestBuildFilterPlanAppliesFadesAfterPlaybackRate(t *testing.T) {
	cfg := cfgWithTracks(2_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{
			Path: "/take.wav", StartNS: 0, EndNS: 2_000_000_000,
			SourceOutNS: 4_000_000_000, PlaybackRate: 2,
			FadeInNS: 100_000_000, FadeOutNS: 200_000_000,
		}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tempo := strings.Index(p.filter, "atempo=2")
	fadeIn := strings.Index(p.filter, "afade=t=in")
	fadeOut := strings.Index(p.filter, "afade=t=out")
	if tempo < 0 || fadeIn < 0 || fadeOut < 0 || !(tempo < fadeIn && fadeIn < fadeOut) {
		t.Fatalf("fades must run after tempo conversion in timeline time: %s", p.filter)
	}
	if !strings.Contains(p.filter, "afade=t=out:st=1.8:d=0.2") {
		t.Fatalf("fade-out must use the 2s timeline duration: %s", p.filter)
	}
}

func TestBuildFilterPlanPreservesPlaybackRatePrecision(t *testing.T) {
	cfg := cfgWithTracks(3_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{{
			Path: "/take.wav", StartNS: 0, EndNS: 1_620_001_620,
			SourceOutNS: 2_000_000_000, PlaybackRate: 1.234567,
		}}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.filter, "atempo=1.234567") {
		t.Fatalf("playback rate precision was rounded: %s", p.filter)
	}
}
