package model

import "math"

// TrackType 区分视频轨与音频轨。
type TrackType string

const (
	TrackVideo TrackType = "video"
	TrackAudio TrackType = "audio"
)

// Timeline 是一条项目时间轴。所有时间统一使用纳秒整数，
// 避免 float64 秒在多次换算中累积误差。
//
// DurationNS 的唯一语义是「节目/视频视口时长」：时间轴 UI 的初始可视
// 范围，通常等于视频时长（方案 §3.2）。它不是混音输出的硬上限——混音
// 输出必须覆盖 ContentEndNS（所有启用片段的最晚结束时间），否则最后
// 一句配音的尾音会被静默截断。
type Timeline struct {
	DurationNS int64
	Tracks     []Track

	// Version 在每次时间轴结构变化时递增，作为混音缓存键的一部分。
	Version int64
}

// ContentEndNS 返回所有启用且未静音音轨中、启用且未静音片段的最晚结束
// 位置（方案 §3.2 的 TimelineContentEndNS）。没有任何有效片段时返回 0。
//
// 混音输出时长 = max(DurationNS, ContentEndNS)：音频允许超出视频画面
// 时长（L3 保留完整语音），超出部分由预览/导出策略决定如何呈现，
// 绝不能在编译或混音阶段被裁掉。
func (t *Timeline) ContentEndNS() int64 {
	var end int64
	for i := range t.Tracks {
		tr := &t.Tracks[i]
		if tr.Type != TrackAudio || !tr.Enabled || tr.Muted {
			continue
		}
		for ci := range tr.Clips {
			cl := &tr.Clips[ci]
			if !cl.Enabled || cl.Muted {
				continue
			}
			if e := cl.EndNS(); e > end {
				end = e
			}
		}
	}
	return end
}

// Track 是一条轨道：视频轨或音频轨，可独立开关、静音、调音量。
type Track struct {
	ID   string
	Name string
	Type TrackType

	Enabled bool
	Muted   bool
	Volume  float64

	Clips []Clip
}

// Clip 是时间轴上的一个片段，引用一个素材，并可以只使用素材的一部分。
//
//	StartNS    片段在时间轴上的起点
//	SourceInNS 使用素材的起点（素材内部时间）
//	SourceOutNS使用素材的终点（素材内部时间）
type Clip struct {
	ID      string
	AssetID string
	// LineID 关联台词业务对象；非台词素材（BGM、音效等）留空。
	LineID string

	StartNS     int64
	SourceInNS  int64
	SourceOutNS int64

	// PlaybackRate 是素材播放速度；0 表示旧项目默认的 1.0 倍。
	// 允许范围由 Timeline Compiler 校验，默认使用保音高的 atempo。
	PlaybackRate float64

	Volume    float64
	Muted     bool
	FadeInNS  int64
	FadeOutNS int64

	Enabled bool

	// AlignLevel 记录该片段生成时命中的对齐级别（L0–L3，方案 §7.4）；
	// 空 表示旧数据或未经对齐。
	AlignLevel string
	// OverflowNS 是对齐后仍越过台词区间、会与下一句重叠的部分；
	// >0 即 L3，UI 需要明显标识。L2/L2F 都收在台词区间内，不算越界。
	OverflowNS int64
}

// EffectivePlaybackRate 返回有效播放速度；0 是旧项目序列化字段的默认值，按 1 倍处理。
func (c Clip) EffectivePlaybackRate() float64 {
	if c.PlaybackRate == 0 {
		return 1
	}
	return c.PlaybackRate
}

// DurationNS 返回片段在时间轴上的时长。源素材时长除以播放速度，
// 使用四舍五入到纳秒，避免浮点秒在时间轴上累计误差。
func (c Clip) DurationNS() int64 {
	if c.SourceInNS < 0 || c.SourceOutNS <= c.SourceInNS {
		return 0
	}
	rate := c.EffectivePlaybackRate()
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0
	}
	duration := float64(c.SourceOutNS-c.SourceInNS) / rate
	if duration <= 0 || duration >= float64(math.MaxInt64) {
		return 0
	}
	return int64(math.Round(duration))
}

// EndNS 返回片段在时间轴上的结束位置；非法或溢出时返回 0。
func (c Clip) EndNS() int64 {
	duration := c.DurationNS()
	if c.StartNS < 0 || duration <= 0 || c.StartNS > math.MaxInt64-duration {
		return 0
	}
	return c.StartNS + duration
}

// NSToSamples 把非负纳秒时间换算成最接近的采样点数。
// 采用拆分乘法，避免长时间轴直接 ns*sampleRate 溢出；
// 超出 int64 表示范围时饱和到 MaxInt64。
func NSToSamples(ns int64, sampleRate int) int64 {
	if ns <= 0 || sampleRate <= 0 {
		return 0
	}
	rate := int64(sampleRate)
	if rate > math.MaxInt64/1_000_000_000 {
		return math.MaxInt64
	}
	whole, rem := ns/1_000_000_000, ns%1_000_000_000
	if whole > math.MaxInt64/rate {
		return math.MaxInt64
	}
	base := whole * rate
	fraction := rem * rate / 1_000_000_000
	if rem*rate%1_000_000_000 >= 500_000_000 {
		fraction++
	}
	if base > math.MaxInt64-fraction {
		return math.MaxInt64
	}
	return base + fraction
}

// SamplesToNS 把非负采样点数换算成最接近的纳秒；
// 超出 int64 表示范围时饱和到 MaxInt64。
func SamplesToNS(samples int64, sampleRate int) int64 {
	if samples <= 0 || sampleRate <= 0 {
		return 0
	}
	rate := int64(sampleRate)
	whole, rem := samples/rate, samples%rate
	if whole > math.MaxInt64/1_000_000_000 || rate > math.MaxInt64/1_000_000_000 {
		return math.MaxInt64
	}
	base := whole * 1_000_000_000
	fraction := rem * 1_000_000_000 / rate
	if rem*1_000_000_000%rate >= (rate+1)/2 {
		fraction++
	}
	if base > math.MaxInt64-fraction {
		return math.MaxInt64
	}
	return base + fraction
}

// SecondsToNS 把秒（float64）换算成纳秒。仅用于读取旧的 float64 字段。
func SecondsToNS(sec float64) int64 {
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0
	}
	ns := sec * 1_000_000_000
	if ns >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	if ns <= float64(math.MinInt64) {
		return math.MinInt64
	}
	return int64(math.Round(ns))
}

// NStoSeconds 把纳秒换算成秒（float64），用于 UI 展示与兼容旧接口。
func NStoSeconds(ns int64) float64 { return float64(ns) / 1_000_000_000 }

// Normalize 修正时间轴里明显非法的数值，保证下游混音拿到一致的数据：
// 音量落在 [0, 1]，片段的 SourceOut 不早于 SourceIn。
func (t *Timeline) Normalize() {
	for ti := range t.Tracks {
		tr := &t.Tracks[ti]
		if tr.Volume <= 0 {
			tr.Volume = 1
		}
		for ci := range tr.Clips {
			cl := &tr.Clips[ci]
			if cl.Volume <= 0 {
				cl.Volume = 1
			}
			if cl.SourceOutNS < cl.SourceInNS {
				cl.SourceOutNS = cl.SourceInNS
			}
			if cl.PlaybackRate == 0 {
				cl.PlaybackRate = 1
			}
			if cl.FadeInNS < 0 {
				cl.FadeInNS = 0
			}
			if cl.FadeOutNS < 0 {
				cl.FadeOutNS = 0
			}
		}
	}
}
