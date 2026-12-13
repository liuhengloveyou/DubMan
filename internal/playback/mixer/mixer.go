// Package mixer 把多条时间轴音轨混合成一路统一格式的音频文件。
//
// 第一版用随包 FFmpeg 的 filter_complex 实现：adelay 定位、atrim 裁剪、
// volume 调音量、afade 淡入淡出、amix 真正混音（不是 amerge 合声道）、
// apad 补足时长。
package mixer

import "context"

// Input 是一条素材片段：路径、在时间轴上的起止位置、音量与淡入淡出。
type Input struct {
	Path         string
	StartNS      int64
	EndNS        int64   // 时间轴上的结束位置；EndNS-StartNS 为片段时长
	SourceInNS   int64   // 素材内部的入点；0 表示从素材开头开始
	SourceOutNS  int64   // 素材内部出点；0 表示按时间轴时长与播放速度推算
	PlaybackRate float64 // 素材播放速度；0 表示旧配置默认 1.0 倍

	Volume float64
	Muted  bool

	FadeInNS  int64
	FadeOutNS int64
}

// Track 是一条音轨：可开关、静音、整体音量，含多个片段。
type Track struct {
	Enabled bool
	Muted   bool
	Volume  float64

	Inputs []Input
}

// Config 是一次混音的全部参数。
type Config struct {
	SampleRate int
	Channels   int

	// DurationNS 是输出总时长（内容结束时间）：所有启用片段的最晚结束
	// 位置（方案 §3.2/§5.10）。它不是节目/视频时长，混音不会按它截断
	// 任何片段；apad 只把较短的轨补足到该长度。
	DurationNS int64

	Tracks []Track
}

// Mixer 把 Config 描述的音轨渲染到 output。progress 报 0–1 进度，可为 nil。
type Mixer interface {
	Render(ctx context.Context, config Config, output string, progress func(float64)) error
}

// ErrMissing 表示找不到随包内置的 ffmpeg。
var ErrMissing = errMissing{}

type errMissing struct{}

func (errMissing) Error() string { return "未找到本地混音工具" }
