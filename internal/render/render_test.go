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
		// L3 保留完整音频：混音输出按内容结束时间覆盖越界部分，
		// 呈现方式由 ExportPolicy 决定，不阻塞导出。
		if err := ValidateProject(p); err != nil {
			t.Fatalf("越界片段不应阻塞导出：%v", err)
		}
	})

	t.Run("clip fully outside timeline is allowed", func(t *testing.T) {
		p := clone()
		// 起点已越过节目时长：同样是合法片段（方案 §5.9），混音与导出
		// 策略负责呈现，不再在验证层判为错误。
		p.Timeline.Tracks[1].Clips[0].StartNS = model.SecondsToNS(9)
		p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(1)
		if err := ValidateProject(p); err != nil {
			t.Fatalf("节目外片段不应阻塞导出：%v", err)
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

func TestValidateProjectReportRejectsDialogueOverlapAndMissingTake(t *testing.T) {
	p := validProject(t.TempDir())
	p.Lines = []model.Line{
		{ID: 1, Status: model.TakeReady, ActiveTakeID: "take-1", Takes: []model.Take{{ID: "take-1", Path: p.Assets[0].Path, Status: model.TakeReady}}},
		{ID: 2, Status: model.TakePending},
	}
	p.Timeline.Tracks[1].Clips = append(p.Timeline.Tracks[1].Clips, model.Clip{
		ID: "c2", AssetID: "a1", LineID: "2", StartNS: model.SecondsToNS(1),
		SourceOutNS: model.SecondsToNS(2), Enabled: true,
	})
	p.Timeline.Tracks[1].Clips[0].LineID = "1"

	report := ValidateProjectReport(p)
	if report.Passed() {
		t.Fatal("expected validation errors")
	}
	if len(report.Errors) < 2 {
		t.Fatalf("expected missing take and overlap errors, got %+v", report.Errors)
	}
	var missingTake, overlap bool
	for _, issue := range report.Errors {
		switch issue.Code {
		case "take_missing":
			missingTake = true
		case "dialogue_overlap":
			overlap = true
		}
	}
	if !missingTake || !overlap {
		t.Fatalf("report did not contain expected issues: %+v", report.Errors)
	}
}

func TestValidateProjectReportTreatsL3AsBlocking(t *testing.T) {
	p := validProject(t.TempDir())
	p.Lines = []model.Line{{ID: 1, Status: model.TakeReady, ActiveTakeID: "take-1", Takes: []model.Take{{ID: "take-1", Path: p.Assets[0].Path, Status: model.TakeReady}}}}
	p.Timeline.Tracks[1].Clips[0].LineID = "1"
	p.Timeline.Tracks[1].Clips[0].AlignLevel = model.AlignL3
	p.Timeline.Tracks[1].Clips[0].OverflowNS = model.SecondsToNS(0.25)

	report := ValidateProjectReport(p)
	if report.Passed() {
		t.Fatal("L3 overflow must block export")
	}
	if len(report.Errors) != 1 || report.Errors[0].Code != "dialogue_overflow" {
		t.Fatalf("unexpected report: %+v", report.Errors)
	}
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
		"case \"$*\" in\n" +
		"  *\"-f null\"*) echo \"Duration: 00:00:05.00\" >&2; exit 0;;\n" +
		"esac\n" +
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

// writeFakeFFmpeg 写一个可记录参数的假 ffmpeg：混音封装时产出假成片，
// 媒体验证调用（-f null）时报告指定时长。
func writeFakeFFmpeg(t *testing.T, dir, logFile, probeDuration string) string {
	t.Helper()
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> " + strconv.Quote(logFile) + "\n" +
		"case \"$*\" in\n" +
		"  *\"-f null\"*) echo \"Duration: " + probeDuration + "\" >&2; exit 0;;\n" +
		"esac\n" +
		"echo frame=1 time=00:00:02.50 >&2\n" +
		"for a in \"$@\"; do last=$a; done\n" +
		"dd if=/dev/zero bs=2048 count=1 2>/dev/null > \"$last\"\n"
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(binDir, "ffmpeg")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir
}

// 方案 §5.13 策略 2（默认音频优先）：配音 2s 超出视频 1s 时，画面冻结
// 最后一帧延长到 7s，音频完整保留。
func TestRenderAudioFirstFreezesVideoWhenDubLonger(t *testing.T) {
	dir := t.TempDir()
	p := validProject(dir)
	p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(7) // end = 7s > 5s
	logFile := filepath.Join(dir, "args.txt")
	binDir := writeFakeFFmpeg(t, filepath.Join(dir, "binroot"), logFile, "00:00:07.00")

	out := filepath.Join(dir, "out.mp4")
	r := NewFFmpeg(binDir, &fakeMix{})
	if err := r.Render(context.Background(), Config{Project: p, OutputPath: out}, nil); err != nil {
		t.Fatalf("Render: %v", err)
	}
	text, _ := os.ReadFile(logFile)
	s := string(text)
	for _, want := range []string{"-t", "7", "apad,atrim=duration=7", "tpad=stop_mode=clone", "-c:v", "libx264"} {
		if !strings.Contains(s, want) {
			t.Errorf("args missing %q: %s", want, s)
		}
	}
	if strings.Contains(s, "-shortest") {
		t.Errorf("must not use -shortest: %s", s)
	}
}

// 方案 §5.13 策略 1：保持视频时长且配音越界 → 明确报错，绝不静默截断。
func TestRenderVideoDurationPolicyRejectsOverflow(t *testing.T) {
	dir := t.TempDir()
	p := validProject(dir)
	p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(7)
	out := filepath.Join(dir, "out.mp4")
	r := NewFFmpeg(filepath.Join(dir, "bin"), &fakeMix{})
	err := r.Render(context.Background(), Config{
		Project: p, OutputPath: out,
		Policy: ExportPolicy{Mode: ExportVideoDuration},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "音频优先") {
		t.Fatalf("期望显式报错并提示策略选择，got %v", err)
	}
}

// 方案 §5.13 策略 3：自定义结束时间按用户显式选择执行。
func TestRenderCustomEndPolicy(t *testing.T) {
	dir := t.TempDir()
	p := validProject(dir)
	p.Timeline.Tracks[1].Clips[0].SourceOutNS = model.SecondsToNS(7)
	logFile := filepath.Join(dir, "args.txt")
	binDir := writeFakeFFmpeg(t, filepath.Join(dir, "binroot"), logFile, "00:00:06.00")

	out := filepath.Join(dir, "out.mp4")
	r := NewFFmpeg(binDir, &fakeMix{})
	if err := r.Render(context.Background(), Config{
		Project: p, OutputPath: out,
		Policy: ExportPolicy{Mode: ExportCustomEnd, CustomEndNS: model.SecondsToNS(6)},
	}, nil); err != nil {
		t.Fatalf("Render: %v", err)
	}
	text, _ := os.ReadFile(logFile)
	s := string(text)
	for _, want := range []string{"-t", "6", "apad,atrim=duration=6", "tpad=stop_mode=clone"} {
		if !strings.Contains(s, want) {
			t.Errorf("args missing %q: %s", want, s)
		}
	}
}

// 导出后验证：用假 ffmpeg 全量解码并校验时长。
func TestValidateOutputChecksDuration(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\necho \"Duration: 00:00:04.20\" >&2\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if err := os.WriteFile(out, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateOutput(out, 4.0, fake); err != nil {
		t.Fatalf("时长在容差内应通过：%v", err)
	}
	if err := ValidateOutput(out, 6.0, fake); err == nil || !strings.Contains(err.Error(), "时长不完整") {
		t.Fatalf("时长偏差超容差应报错，got %v", err)
	}
	broken := filepath.Join(dir, "broken.mp4")
	scriptFail := "#!/bin/sh\necho \"corrupt data\" >&2\nexit 1\n"
	if err := os.WriteFile(fake, []byte(scriptFail), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateOutput(broken, 4.0, fake); err == nil || !strings.Contains(err.Error(), "解码") {
		t.Fatalf("无法解码的成片应报错，got %v", err)
	}
}
