package render

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"DubMan/internal/model"
)

func validProject(dir string) model.Project {
	video := filepath.Join(dir, "in.mp4")
	mix := filepath.Join(dir, "take.wav")
	_ = os.WriteFile(video, []byte("video-data-1234567890"), 0o600)
	_ = os.WriteFile(mix, []byte("wav-data-1234"), 0o600)
	return model.Project{
		ID: "p1", VideoPath: video, Duration: 5,
		Assets: []model.Asset{{ID: "a1", Type: model.AssetAudio, Path: mix, Audio: &model.AudioFormat{SampleRate: 24000}}},
		Timeline: model.Timeline{DurationNS: model.SecondsToNS(5), Tracks: []model.Track{
			{ID: "v", Type: model.TrackVideo, Enabled: true},
			{ID: "d", Type: model.TrackAudio, Enabled: true, Clips: []model.Clip{
				{ID: "c1", AssetID: "a1", StartNS: 0, SourceOutNS: model.SecondsToNS(2), Enabled: true},
			}},
		}},
	}
}

func TestValidateProjectOK(t *testing.T) {
	p := validProject(t.TempDir())
	if err := ValidateProject(p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateProjectChecks(t *testing.T) {
	dir := t.TempDir()
	// clone 深拷贝关键结构，避免子测试共享 slice 底层数组互相污染。
	clone := func() model.Project {
		p := validProject(dir)
		p.Timeline.Tracks = append([]model.Track(nil), p.Timeline.Tracks...)
		p.Timeline.Tracks[1].Clips = append([]model.Clip(nil), p.Timeline.Tracks[1].Clips...)
		p.Assets = append([]model.Asset(nil), p.Assets...)
		p.Assets[0].Audio = &model.AudioFormat{SampleRate: 24000}
		return p
	}

	t.Run("no video", func(t *testing.T) {
		p := clone()
		p.VideoPath = ""
		if err := ValidateProject(p); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("working line", func(t *testing.T) {
		p := clone()
		p.Lines = []model.Line{{ID: 1, Status: model.TakeWorking}}
		if err := ValidateProject(p); err == nil || !strings.Contains(err.Error(), "生成中") {
			t.Fatalf("expected working-line error, got %v", err)
		}
	})

	t.Run("missing asset", func(t *testing.T) {
		p := clone()
		p.Timeline.Tracks[1].Clips[0].AssetID = "nope"
		if err := ValidateProject(p); err == nil {
			t.Fatal("expected missing asset error")
		}
	})

	t.Run("clip beyond timeline end is allowed", func(t *testing.T) {
		p := clone()
		p.Timeline.Tracks[1].Clips[0].StartNS = model.SecondsToNS(4)
		p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(3) // end = 7s > 5s
		// L3 保留完整音频，越界部分由 Compiler 按节目时长截断，不阻塞导出。
		if err := ValidateProject(p); err != nil {
			t.Fatalf("越界片段不应阻塞导出：%v", err)
		}
	})

	t.Run("clip starts outside timeline", func(t *testing.T) {
		p := clone()
		p.Timeline.Tracks[1].Clips[0].StartNS = model.SecondsToNS(9)
		p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(1)
		if err := ValidateProject(p); err == nil || !strings.Contains(err.Error(), "起点已在时间轴之外") {
			t.Fatalf("expected out-of-timeline error, got %v", err)
		}
	})

	t.Run("all muted", func(t *testing.T) {
		p := clone()
		p.Timeline.Tracks[1].Muted = true
		if err := ValidateProject(p); err == nil || !strings.Contains(err.Error(), "没有启用") {
			t.Fatalf("expected all-muted error, got %v", err)
		}
	})

	t.Run("bad sample rate", func(t *testing.T) {
		p := clone()
		p.Assets[0].Audio.SampleRate = 4000
		if err := ValidateProject(p); err == nil || !strings.Contains(err.Error(), "采样率") {
			t.Fatalf("expected sample rate error, got %v", err)
		}
	})
}

type fakeMix struct {
	called bool
	err    error
}

func (f *fakeMix) Mix(ctx context.Context, p model.Project, output string, progress func(float64)) error {
	f.called = true
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(output, []byte("mixed-wav-data"), 0o600)
}

func TestRenderWithFakeFFmpeg(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本假二进制只在 unix 上可用")
	}
	dir := t.TempDir()
	p := validProject(dir)
	logFile := filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> " + strconv.Quote(logFile) + "\n" +
		"echo frame=1 time=00:00:02.50 >&2\n" +
		"for a in \"$@\"; do last=$a; done\n" +
		"dd if=/dev/zero bs=2048 count=1 2>/dev/null > \"$last\"\n"
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "out.mp4")
	fm := &fakeMix{}
	r := NewFFmpeg(binDir, fm)
	var ratios []float64
	if err := r.Render(context.Background(), Config{Project: p, OutputPath: out}, func(x float64) { ratios = append(ratios, x) }); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !fm.called {
		t.Fatal("mix provider not called")
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("output missing: %v", err)
	}
	args, _ := os.ReadFile(logFile)
	text := string(args)
	for _, want := range []string{"-t", "5", "atrim=duration=5", "-map", "0:v:0", "1:a:0", "-shortest"} {
		if want == "-shortest" {
			if strings.Contains(text, want) {
				t.Errorf("must not use -shortest: %s", text)
			}
			continue
		}
		if !strings.Contains(text, want) {
			t.Errorf("args missing %q: %s", want, text)
		}
	}
	if len(ratios) == 0 || ratios[len(ratios)-1] < 0.99 {
		t.Fatalf("progress did not reach 1: %v", ratios)
	}
}

func TestRenderMixFailure(t *testing.T) {
	dir := t.TempDir()
	p := validProject(dir)
	out := filepath.Join(dir, "out.mp4")
	fm := &fakeMix{err: errors.New("boom")}
	r := NewFFmpeg(filepath.Join(dir, "nobin"), fm)
	if err := r.Render(context.Background(), Config{Project: p, OutputPath: out}, nil); err == nil {
		t.Fatal("expected error from mix provider")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("output should not exist on failure")
	}
}

func TestRenderBinaryMissing(t *testing.T) {
	dir := t.TempDir()
	p := validProject(dir)
	r := NewFFmpeg(filepath.Join(dir, "nobin"), &fakeMix{})
	err := r.Render(context.Background(), Config{Project: p, OutputPath: filepath.Join(dir, "o.mp4")}, nil)
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}
}
