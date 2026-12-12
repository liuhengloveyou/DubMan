// Package audioformat 定义混音管线内部统一的音频格式。
//
// 原始素材可以是任意采样率、声道数和位深；进入混音管线前统一解码、
// 重采样、转声道到本格式，保证多路混合结果确定、可复现。
package audioformat

// SampleType 描述采样值的表示方式。
type SampleType string

const (
	Float32 SampleType = "float32"
	PCM16   SampleType = "pcm16"
)

// Format 是混音内部的标准格式。
type Format struct {
	SampleRate int
	Channels   int
	SampleType SampleType
}

// Standard 返回推荐的内部混音格式：48kHz / 立体声 / float32。
// 48kHz 是视频常见音频采样率，双声道适合成片，float32 便于音量运算。
func Standard() Format {
	return Format{SampleRate: 48000, Channels: 2, SampleType: Float32}
}

// Valid 报告格式是否可用于混音。
func (f Format) Valid() bool {
	return f.SampleRate > 0 && f.Channels > 0 && f.SampleType != ""
}
