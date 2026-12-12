// Package export 把换声后的音轨与原视频画面封装成 mp4 成片。
// 画面流不重编码（-c:v copy），只有音轨走 AAC 编码，因此出片很快。
package export

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"DubMan/internal/platform"
)

// ErrMissing 表示找不到随包内置的 ffmpeg。
var ErrMissing = errors.New("未找到本地封装工具")

// Muxer 把视频画面与换声后的音轨封装成 mp4。
type Muxer interface {
	// Mux 将 video 的画面（不重编码）与 audio 音轨封装写入 out。
	// totalSeconds 是视频时长，用于把 ffmpeg 的 time= 进度换算成 0–1 比例，
	// 传 0 表示不报进度。onProgress 可为 nil。
	Mux(ctx context.Context, video, audio, out string, totalSeconds float64, onProgress func(ratio float64)) error
}

// PreviewMuxer 是预览专用的封装能力：显式给定项目时长，不使用 -shortest。
// 未实现该接口的 Muxer 只能用于导出；预览管理器会退化为普通 Mux，
// 但正式 FFmpeg 实现必须提供它（方案 §12.1：预览不靠最短流决定时长）。
type PreviewMuxer interface {
	MuxPreview(ctx context.Context, video, audio, out string, durationNS int64, onProgress func(ratio float64)) error
}

// FFmpeg 用随包内置的 ffmpeg 实现 Muxer；dir 为空时自动探测。
type FFmpeg struct{ dir string }

func NewFFmpeg(dir string) *FFmpeg { return &FFmpeg{dir: dir} }

func (f *FFmpeg) binary() (string, error) {
	dir := f.dir
	if dir == "" {
		dir = platform.ResolveFFmpegDir()
	}
	if dir == "" {
		return "", ErrMissing
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return "", fmt.Errorf("%w：%s", ErrMissing, path)
	}
	return path, nil
}

func (f *FFmpeg) Mux(ctx context.Context, video, audio, out string, totalSeconds float64, onProgress func(ratio float64)) error {
	args := []string{
		"-map", "0:v:0", "-map", "1:a:0",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "160k",
		"-shortest", "-movflags", "+faststart",
	}
	return f.runMux(ctx, video, audio, out, totalSeconds, args, onProgress)
}

// MuxPreview 用显式时长封装预览：画面不重编码，音轨 AAC，
// 时长由项目 Timeline 决定（-t），不依赖 -shortest，也不靠音轨长度猜。
func (f *FFmpeg) MuxPreview(ctx context.Context, video, audio, out string, durationNS int64, onProgress func(ratio float64)) error {
	if durationNS <= 0 {
		return fmt.Errorf("预览时长无效")
	}
	seconds := float64(durationNS) / float64(time.Second)
	return f.runMux(ctx, video, audio, out, seconds, previewArgs(durationNS), onProgress)
}

// previewArgs 构造预览封装参数。显式 -t 决定时长，-af apad 保证音轨不足时
// 不提前结束；绝不传 -shortest（方案 §12.1）。
func previewArgs(durationNS int64) []string {
	return []string{
		"-map", "0:v:0", "-map", "1:a:0",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "160k",
		"-t", fmt.Sprintf("%.6f", float64(durationNS)/float64(time.Second)),
		"-af", "apad", "-movflags", "+faststart",
	}
}

func (f *FFmpeg) runMux(ctx context.Context, video, audio, out string, totalSeconds float64, extraArgs []string, onProgress func(ratio float64)) error {
	bin, err := f.binary()
	if err != nil {
		return err
	}
	if _, err := os.Stat(video); err != nil {
		return fmt.Errorf("无法读取原视频：%w", err)
	}
	if _, err := os.Stat(audio); err != nil {
		return fmt.Errorf("无法读取换声音轨：%w", err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return err
	}
	final := out
	out = final + ".partial.mp4"
	defer func() { _ = os.Remove(out) }()

	args := []string{"-nostdin", "-y", "-hide_banner", "-i", video, "-i", audio}
	args = append(args, extraArgs...)
	args = append(args, out)
	cmd := exec.CommandContext(ctx, bin, args...)
	platform.ConfigureProcess(cmd)
	// 用手动管道读 stderr：exec.StderrPipe 会在 Wait 时关闭读端，
	// 进度与错误摘要就抢不到输出；手动管道由父进程在读完后关闭。
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return fmt.Errorf("启动封装工具失败：%w", err)
	}
	_ = pw.Close() // 子进程持有写端；父进程只留读端
	tail := trackProgress(pr, totalSeconds, onProgress)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			// 先等读端 goroutine 走完（拿到 EOF）再关管道：
			// 并发的 Close+Read 不安全，可能卡死或 panic。
			_ = tail()
			_ = pr.Close()
			return ctx.Err()
		}
		summary := tail()
		_ = pr.Close()
		return fmt.Errorf("封装失败：%v\n%s", err, summary)
	}
	// 读完 stderr 再返回，保证进度回调先于 Mux 返回送达。
	_ = tail()
	_ = pr.Close()
	if err := os.Rename(out, final); err != nil {
		return err
	}
	return nil
}

var timeArg = regexp.MustCompile(`\btime=(\d+):(\d{2}):(\d+(?:\.\d+)?)`)

// trackProgress 边读 ffmpeg 的 stderr 边解析 time= 进度，返回取错误摘要的函数。
// stderr 不排空会卡住 ffmpeg，所以无论如何都要读完。
func trackProgress(stderr io.Reader, totalSeconds float64, onProgress func(ratio float64)) func() string {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	done := make(chan []string, 1) // 带缓冲：成功路径不取摘要时 goroutine 也能退出
	go func() {
		var last []string
		for scanner.Scan() {
			line := scanner.Text()
			last = append(append([]string(nil), last...), line)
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

// FmtProgress 把 0–1 比例与秒数变成给用户看的进度文案。
func FmtProgress(ratio float64, totalSeconds float64) string {
	if totalSeconds > 0 {
		return fmt.Sprintf("正在封装 %d%%（约 %.0f / %.0f 秒）", int(ratio*100), ratio*totalSeconds, totalSeconds)
	}
	return "正在封装…"
}
