// Package render 把项目时间轴渲染成最终成片。
//
// Render Engine 与实时预览共用同一个 Timeline Compiler 产出的混音：
// 先编译混音，再用 FFmpeg 封装画面与音频，并显式控制成片时长
// （不再依赖 -shortest 隐式决定）。导出前验证素材，导出后验证成片，
// 全程写临时文件，成功后原子替换，失败不破坏已有成片。
package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"DubMan/internal/model"
	"DubMan/internal/platform"
)

// ExportMode 决定成片的结束边界（方案 §5.13：导出长度策略必须显式化，
// 不允许静默丢弃最后一句配音）。
type ExportMode string

const (
	// ExportAudioFirst 音频优先（默认）：配音超出视频时，画面冻结最后一帧
	// 延长到音频结束；音频完整保留，绝不静默截断。
	ExportAudioFirst ExportMode = ""
	// ExportVideoDuration 保持视频时长。启用音频超出视频时长时 Render
	// 返回明确错误，由用户先选择其他策略或裁剪片段。
	ExportVideoDuration ExportMode = "video"
	// ExportCustomEnd 用户显式指定结束时间；超出该点的音频被显式裁剪
	//（这是用户的明确选择，UI 负责提前展示裁剪后果）。
	ExportCustomEnd ExportMode = "custom"
)

// ExportPolicy 是一次导出的结束边界策略。零值即 ExportAudioFirst。
type ExportPolicy struct {
	Mode        ExportMode
	CustomEndNS int64 // Mode == ExportCustomEnd 时生效
}

// Config 是一次渲染的全部参数。
type Config struct {
	Project model.Project

	OutputPath string

	VideoCodec  string
	AudioCodec  string
	AudioBitrate string

	Policy ExportPolicy
}

// MixProvider 由 Timeline Compiler 实现：把项目时间轴编译成一路混音 WAV。
// Render Engine 依赖这个抽象而非具体的 timeline 包，避免包耦合。
type MixProvider interface {
	Mix(ctx context.Context, project model.Project, output string, progress func(float64)) error
}

// Renderer 把 Config 渲染成成片。
type Renderer interface {
	Render(ctx context.Context, config Config, progress func(float64)) error
}

// FFmpeg 用随包 FFmpeg 实现 Renderer。
type FFmpeg struct {
	dir string
	mix MixProvider
}

func NewFFmpeg(dir string, mix MixProvider) *FFmpeg {
	return &FFmpeg{dir: dir, mix: mix}
}

var _ Renderer = (*FFmpeg)(nil)

// ErrMissing 表示找不到随包 ffmpeg。
var ErrMissing = errors.New("未找到本地封装工具")

func (f *FFmpeg) binary() (string, error) {
	dir := f.dir
	if dir == "" {
		dir = platform.ResolveFFmpegDir()
	}
	if dir == "" {
		return "", ErrMissing
	}
	path := filepath.Join(dir, platform.FFmpegName())
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return "", fmt.Errorf("%w：%s", ErrMissing, path)
	}
	return path, nil
}
