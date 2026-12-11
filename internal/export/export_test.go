package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

func TestParseProgress(t *testing.T) {
	cases := []struct {
		line  string
		want  float64
		total float64
		ok    bool
	}{
		{"frame= 12 fps=0.0 q=-1.0 size=128 time=00:00:02.50 bitrate=...", 0.25, 10, true},
		{"frame=  1 fps=0.0 q=-1.0 size=256 time=00:01:00.00 bitrate=", 0.5, 120, true},
		{"video:1kB audio:2kB subtitle:0kB other:0kbps", 0, 10, false},
		{"time=00:00:0.25", 0.025, 10, true}, // 秒位允许个位数，宽松接受
		{"time=01:02:03.5", (3600 + 120 + 3.5) / 4000, 4000, true},
	}
	for _, tc := range cases {
		got, ok := parseProgress(tc.line, tc.total)
		if ok != tc.ok {
			t.Errorf("parseProgress(%q) ok=%v, want %v", tc.line, ok, tc.ok)
			continue
		}
		if ok && (got < tc.want-1e-9 || got > tc.want+1e-9) {
			t.Errorf("parseProgress(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}

func TestParseProgressCapsAtOne(t *testing.T) {
	got, ok := parseProgress("time=00:10:00.00", 60)
	if !ok || got != 1 {
		t.Fatalf("ratio = %v ok=%v, want 1/true", got, ok)
	}
}

func TestFFmpegBinaryMissing(t *testing.T) {
	f := NewFFmpeg(filepath.Join(t.TempDir(), "nowhere"))
	err := f.Mux(context.Background(), "a", "b", "c", 0, nil)
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}
}

// TestFFmpegRunsFakeBinary 用一个 shell 脚本冒充 ffmpeg：
// 检查调用参数并产出输出文件，验证进度回调与错误透传。
func TestFFmpegRunsFakeBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本假二进制只在 unix 上可用")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "in.mp4")
	audio := filepath.Join(dir, "dub.wav")
	out := filepath.Join(dir, "out.mp4")
	argsFile := filepath.Join(dir, "args.txt")
	for _, name := range []string{video, audio} {
		if err := os.WriteFile(name, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\n" +
		"echo args=$# >> " + strconv.Quote(argsFile) + "\n" +
		"echo frame=1 time=00:00:05.00 >&2\n" +
		"echo \"$@\" >> " + strconv.Quote(argsFile) + "\n" +
		"touch " + strconv.Quote(out+".partial.mp4") + "\n"
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "ffmpeg")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	f := NewFFmpeg(binDir)
	var ratios []float64
	err := f.Mux(context.Background(), video, audio, out, 10, func(r float64) { ratios = append(ratios, r) })
	if err != nil {
		t.Fatalf("Mux: %v", err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("output not produced: %v", err)
	}
	if len(ratios) != 1 || ratios[0] != 0.5 {
		t.Fatalf("progress = %v, want [0.5]", ratios)
	}
	args, _ := os.ReadFile(argsFile)
	text := string(args)
	for _, want := range []string{"-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", video, audio} {
		if !containsArg(text, want) {
			t.Errorf("ffmpeg args missing %q: %s", want, text)
		}
	}
	if !containsArg(text, out+".partial.mp4") && !containsArg(text, out) {
		t.Errorf("ffmpeg args missing output path: %s", text)
	}
}

func containsArg(text, want string) bool {
	for _, field := range splitFields(text) {
		if field == want {
			return true
		}
	}
	return false
}

func splitFields(text string) []string {
	var out []string
	for _, line := range splitLines(text) {
		field := ""
		for _, r := range line + " " {
			if r == ' ' || r == '\t' {
				if field != "" {
					out = append(out, field)
					field = ""
				}
				continue
			}
			field += string(r)
		}
	}
	return out
}

func splitLines(text string) []string {
	var out []string
	cur := ""
	for _, r := range text {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// TestFFmpegFailureSurfacesStderr 验证失败时把真实错误透传给用户。
func TestFFmpegFailureSurfacesStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本假二进制只在 unix 上可用")
	}
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho conversion failed: bad stream >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(binDir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "in.mp4")
	audio := filepath.Join(dir, "dub.wav")
	for _, name := range []string{video, audio} {
		if err := os.WriteFile(name, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := NewFFmpeg(binDir)
	err := f.Mux(context.Background(), video, audio, filepath.Join(dir, "out.mp4"), 0, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !containsAll(err.Error(), "conversion failed: bad stream") {
		t.Errorf("error should carry ffmpeg stderr, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.mp4")); !os.IsNotExist(err) {
		t.Errorf("failed run must not leave an output file")
	}
}

func containsAll(text string, wants ...string) bool {
	for _, w := range wants {
		if !contains(text, w) {
			return false
		}
	}
	return true
}

func contains(text, sub string) bool {
	return len(sub) == 0 || indexOf(text, sub) >= 0
}

func indexOf(text, sub string) int {
	for i := 0; i+len(sub) <= len(text); i++ {
		if text[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
