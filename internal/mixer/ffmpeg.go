package mixer

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"DubMan/internal/audioformat"
	"DubMan/internal/platform"
)

// FFmpeg 用随包 FFmpeg 实现 Mixer。dir 为空时自动探测。
type FFmpeg struct{ dir string }

func NewFFmpeg(dir string) *FFmpeg { return &FFmpeg{dir: dir} }

var _ Mixer = (*FFmpeg)(nil)

func (f *FFmpeg) binary() (string, error) {
	dir := f.dir
	if dir == "" {
		dir = platform.ResolveFFmpegDir()
	}
	if dir == "" {
		return "", ErrMissing
	}
	name := platform.FFmpegName()
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return "", fmt.Errorf("%w：%s", ErrMissing, path)
	}
	return path, nil
}

// Render 把配置里的所有音轨混合到 output。输出为统一格式的 WAV。
func (f *FFmpeg) Render(ctx context.Context, cfg Config, output string, progress func(float64)) error {
	bin, err := f.binary()
	if err != nil {
		return err
	}
	plan, err := buildFilterPlan(cfg)
	if err != nil {
		return err
	}
	// 校验输入素材存在（lavfi 源除外），在启动 FFmpeg 前给出明确错误。
	for _, in := range plan.inputs {
		if in.lavfi {
			continue
		}
		if st, err := os.Stat(in.path); err != nil || st.IsDir() || st.Size() == 0 {
			return fmt.Errorf("音频素材不可用：%s", in.path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return err
	}

	rate := cfg.SampleRate
	if rate <= 0 {
		rate = audioformat.Standard().SampleRate
	}
	channels := cfg.Channels
	if channels <= 0 {
		channels = audioformat.Standard().Channels
	}

	args := []string{"-nostdin", "-y", "-hide_banner"}
	for _, in := range plan.inputs {
		if in.lavfi {
			args = append(args, "-f", "lavfi", "-i", in.path)
		} else {
			args = append(args, "-i", in.path)
		}
	}
	args = append(args,
		"-filter_complex", plan.filter,
		"-map", plan.outputLabel,
		"-ar", fmt.Sprint(rate),
		"-ac", fmt.Sprint(channels),
		"-c:a", "pcm_s16le",
	)
	out := output + ".partial.wav"
	args = append(args, out)
	defer func() { _ = os.Remove(out) }()

	cmd := exec.CommandContext(ctx, bin, args...)
	platform.ConfigureProcess(cmd)
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return fmt.Errorf("启动混音工具失败：%w", err)
	}
	_ = pw.Close()
	tail := trackProgress(pr, float64(cfg.DurationNS)/float64(time.Second), progress)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			_ = tail()
			_ = pr.Close()
			return ctx.Err()
		}
		summary := tail()
		_ = pr.Close()
		return fmt.Errorf("混音失败：%v\n%s", err, summary)
	}
	_ = tail()
	_ = pr.Close()
	if err := os.Rename(out, output); err != nil {
		return err
	}
	return nil
}

var timeArg = regexp.MustCompile(`\btime=(\d+):(\d{2}):(\d+(?:\.\d+)?)`)

// trackProgress 边读 ffmpeg 的 stderr 边解析 time= 进度，返回取错误摘要的函数。
// stderr 不排空会卡住 ffmpeg，所以无论如何都要读完。
func trackProgress(stderr io.Reader, totalSeconds float64, onProgress func(float64)) func() string {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	done := make(chan []string, 1)
	go func() {
		var last []string
		for scanner.Scan() {
			line := scanner.Text()
			last = append(last, line)
			if len(last) > 8 {
				last = last[len(last)-8:]
			}
			if onProgress != nil && totalSeconds > 0 {
				if r, ok := parseProgress(line, totalSeconds); ok {
					onProgress(r)
				}
			}
		}
		done <- last
	}()
	return func() string {
		lines := <-done
		return strings.Join(lines, "\n")
	}
}

func parseProgress(line string, totalSeconds float64) (float64, bool) {
	m := timeArg.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	hours, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	minutes, err := strconv.Atoi(m[2])
	if err != nil {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(m[3], 64)
	if err != nil {
		return 0, false
	}
	sec := float64(hours*3600+minutes*60) + seconds
	return min(sec/totalSeconds, 1), true
}
