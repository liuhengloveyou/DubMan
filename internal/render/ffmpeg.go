package render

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
	"strconv"
	"strings"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/platform"
)

// Render 执行完整渲染流程：
//  1. 导出前验证项目；
//  2. 用 MixProvider 编译时间轴混音（混音覆盖内容结束时间，方案 §5.10）；
//  3. 用 FFmpeg 封装画面与混音，按 ExportPolicy 显式决定成片结束边界
//     （方案 §5.13：音频超出视频时冻结最后一帧或明确报错，绝不静默截断）；
//  4. 导出后用随包 FFmpeg 全量解码并校验时长；
//  5. 原子替换最终文件，失败不破坏已有成片。
func (f *FFmpeg) Render(ctx context.Context, cfg Config, progress func(float64)) error {
	if f.mix == nil {
		return errors.New("混音编译器未初始化")
	}
	if err := ValidateProject(cfg.Project); err != nil {
		return err
	}

	// 视频画面时长：时间轴视口时长（初始等于视频时长），回退项目 Duration。
	videoDurNS := cfg.Project.Timeline.DurationNS
	if videoDurNS <= 0 {
		videoDurNS = model.SecondsToNS(cfg.Project.Duration)
	}
	if videoDurNS <= 0 {
		return errors.New("无法确定视频时长")
	}
	// 内容结束时间：所有启用片段的最晚结束位置（方案 §3.2）。
	contentEndNS := cfg.Project.Timeline.ContentEndNS()
	if contentEndNS < videoDurNS {
		contentEndNS = videoDurNS
	}

	// 成片时长由显式策略决定，不由 -shortest 或固定 -t 隐式决定。
	var outDurNS int64
	freezeVideo := false
	switch cfg.Policy.Mode {
	case ExportVideoDuration:
		if contentEndNS > videoDurNS {
			return fmt.Errorf("配音超出视频时长 %.3fs：保持视频时长会裁掉音频。请改用「音频优先」策略（画面冻结尾帧），或裁剪/移动超出片段后再导出",
				model.NStoSeconds(contentEndNS-videoDurNS))
		}
		outDurNS = videoDurNS
	case ExportCustomEnd:
		if cfg.Policy.CustomEndNS <= 0 {
			return errors.New("自定义结束时间无效")
		}
		outDurNS = cfg.Policy.CustomEndNS
		freezeVideo = outDurNS > videoDurNS
	default: // ExportAudioFirst：音频优先，画面冻结最后一帧。
		outDurNS = contentEndNS
		freezeVideo = outDurNS > videoDurNS
	}
	outDurSec := float64(outDurNS) / float64(time.Second)

	bin, err := f.binary()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.OutputPath), 0o700); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(cfg.OutputPath), ".render-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// 1) 编译时间轴混音（覆盖内容结束时间，可能长于视频）。
	mixPath := filepath.Join(tmpDir, "mix.wav")
	mixProgress := func(r float64) {
		if progress != nil {
			progress(r * 0.4)
		}
	}
	if err := f.mix.Mix(ctx, cfg.Project, mixPath, mixProgress); err != nil {
		return fmt.Errorf("编译时间轴混音失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// 2) FFmpeg 封装：画面复制、音频 AAC，显式 apad+atrim 与 -t 控制时长。
	outTmp := filepath.Join(tmpDir, "final.mp4")
	videoCodec := cfg.VideoCodec
	if videoCodec == "" {
		videoCodec = "copy"
	}
	// tpad 冻结尾帧要求重编码画面；「音频优先 + 画面延长」不能再用 copy。
	if freezeVideo && videoCodec == "copy" {
		videoCodec = "libx264"
	}
	audioCodec := cfg.AudioCodec
	if audioCodec == "" {
		audioCodec = "aac"
	}
	bitrate := cfg.AudioBitrate
	if bitrate == "" {
		bitrate = "192k"
	}
	af := fmt.Sprintf("apad,atrim=duration=%s", fmtSec(outDurSec))
	args := []string{
		"-nostdin", "-y", "-hide_banner",
		"-i", cfg.Project.VideoPath, "-i", mixPath,
		"-map", "0:v:0", "-map", "1:a:0",
		"-c:v", videoCodec, "-c:a", audioCodec, "-b:a", bitrate,
		"-af", af,
	}
	if freezeVideo {
		// 画面结束后克隆最后一帧，直到音频结束（方案 §5.13 策略 2）。
		extraSec := float64(outDurNS-videoDurNS) / float64(time.Second)
		args = append(args, "-vf", fmt.Sprintf("tpad=stop_mode=clone:stop_duration=%s", fmtSec(extraSec)))
	}
	args = append(args, "-t", fmtSec(outDurSec), "-movflags", "+faststart", outTmp)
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
		return fmt.Errorf("启动封装工具失败：%w", err)
	}
	_ = pw.Close()
	tail := trackProgress(pr, outDurSec, func(r float64) {
		if progress != nil {
			progress(0.4 + r*0.6)
		}
	})
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			_ = tail()
			_ = pr.Close()
			return ctx.Err()
		}
		summary := tail()
		_ = pr.Close()
		return fmt.Errorf("封装失败：%v\n%s", err, summary)
	}
	_ = tail()
	_ = pr.Close()
	if err := ctx.Err(); err != nil {
		return err
	}

	// 3) 导出后验证：全量解码 + 时长校验（方案 §5.13）。
	if err := ValidateOutput(outTmp, outDurSec, bin); err != nil {
		return err
	}
	// 4) 原子替换最终文件。
	if err := os.Rename(outTmp, cfg.OutputPath); err != nil {
		return err
	}
	if progress != nil {
		progress(1)
	}
	return nil
}

func fmtSec(sec float64) string {
	s := fmt.Sprintf("%.3f", sec)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" {
		return "0"
	}
	return s
}

var timeArg = regexp.MustCompile(`\btime=(\d+):(\d{2}):(\d+(?:\.\d+)?)`)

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
		return strings.Join(<-done, "\n")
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
