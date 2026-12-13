package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/platform"

	"github.com/egoist/mygo/audio"
)

// AudioExtraction describes a decoded copy of exactly one source audio stream.
// The source container remains untouched; StreamIndex and the source stream's
// start PTS/time base remain the authority for mapping this file to project time.
type AudioExtraction struct {
	StreamIndex int
	SampleRate  int
	Channels    int
	SampleCount int64
	DurationNS  int64
}

// ExtractAudioStream decodes one explicitly selected audio stream to PCM WAV.
// targetRate <= 0 preserves the stream sample rate and channel count. A positive
// targetRate produces mono audio using FFmpeg's swresample high-quality resampler,
// which is suitable for ASR input. streamIndex < 0 selects the first audio stream
// for legacy projects without stream metadata.
func ExtractAudioStream(ctx context.Context, ffmpegPath, sourcePath string, streamIndex int, outputPath string, targetRate int) (AudioExtraction, error) {
	var result AudioExtraction
	if strings.TrimSpace(sourcePath) == "" {
		return result, errors.New("原始媒体路径为空")
	}
	if streamIndex < -1 {
		return result, fmt.Errorf("音轨索引无效：%d", streamIndex)
	}
	if targetRate < 0 {
		return result, fmt.Errorf("目标采样率无效：%d", targetRate)
	}
	if _, err := os.Stat(sourcePath); err != nil {
		return result, fmt.Errorf("读取原始媒体失败：%w", err)
	}
	if ffmpegPath == "" {
		ffmpegPath = ResolveFFmpegPath()
	}
	if ffmpegPath == "" {
		return result, errors.New("找不到 FFmpeg：请配置 DubMan_FFMPEG_PATH、DubMan_FFMPEG_DIR 或 PATH")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return result, err
	}
	tmp := strings.TrimSuffix(outputPath, filepath.Ext(outputPath)) + ".partial.wav"
	_ = os.Remove(tmp)
	args := []string{"-nostdin", "-y", "-hide_banner", "-loglevel", "error", "-i", sourcePath}
	if streamIndex >= 0 {
		args = append(args, "-map", fmt.Sprintf("0:%d", streamIndex))
	} else {
		args = append(args, "-map", "0:a:0")
	}
	args = append(args, "-vn", "-sn", "-dn")
	if targetRate > 0 {
		args = append(args,
			"-af", fmt.Sprintf("aresample=%d:resampler=swr:filter_size=64:phase_shift=10", targetRate),
			"-ac", "1",
		)
	}
	args = append(args, "-c:a", "pcm_s16le", "-rf64", "auto", "-f", "wav", tmp)
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	platform.ConfigureProcess(cmd)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(tmp)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return result, fmt.Errorf("解码音轨 %d 失败：%s", streamIndex, detail)
		}
		return result, fmt.Errorf("解码音轨 %d 失败：%w", streamIndex, err)
	}
	f, err := os.Open(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return result, fmt.Errorf("读取解码后的音轨失败：%w", err)
	}
	decoder, _, decodeErr := audio.NewDecoder(f)
	if decodeErr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return result, fmt.Errorf("解码后的音轨不是有效 WAV：%w", decodeErr)
	}
	rate, channels, frames := decoder.SampleRate(), decoder.Channels(), decoder.Len()
	closeErr := f.Close()
	if closeErr != nil {
		_ = os.Remove(tmp)
		return result, closeErr
	}
	if rate <= 0 || channels <= 0 || frames <= 0 {
		_ = os.Remove(tmp)
		return result, fmt.Errorf("解码后的音轨参数无效：采样率=%d 声道=%d 采样帧=%d", rate, channels, frames)
	}
	if err := os.Rename(tmp, outputPath); err != nil {
		_ = os.Remove(tmp)
		return result, err
	}
	result = AudioExtraction{
		StreamIndex: streamIndex,
		SampleRate: rate,
		Channels: channels,
		SampleCount: frames,
		DurationNS: (frames/int64(rate))*int64(time.Second) + (frames%int64(rate))*int64(time.Second)/int64(rate),
	}
	return result, nil
}

// ResolveFFmpegPath resolves the configured, bundled, or PATH FFmpeg binary.
func ResolveFFmpegPath() string {
	if configured := strings.TrimSpace(os.Getenv("DubMan_FFMPEG_PATH")); configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured
		}
	}
	if dir := platform.ResolveFFmpegDir(); dir != "" {
		path := filepath.Join(dir, platform.FFmpegName())
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	path, _ := exec.LookPath("ffmpeg")
	return path
}
