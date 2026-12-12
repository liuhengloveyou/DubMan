package model

// TrackType 区分视频轨与音频轨。
type TrackType string

const (
	TrackVideo TrackType = "video"
	TrackAudio TrackType = "audio"
)

// Timeline 是一条项目时间轴。所有时间统一使用纳秒整数，
// 避免 float64 秒在多次换算中累积误差。
type Timeline struct {
	DurationNS int64
	Tracks     []Track

	// Version 在每次时间轴结构变化时递增，作为混音缓存键的一部分。
	Version int64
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

	StartNS    int64
	SourceInNS int64
	SourceOutNS int64

	// PlaybackRate 是素材播放速度；0 表示旧项目默认的 1.0 倍。
	// 允许范围由 Timeline Compiler 校验，默认使用保音高的 atempo。
	PlaybackRate float64

	Volume   float64
	Muted    bool
	FadeInNS  int64
	FadeOutNS int64

	Enabled bool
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
	sourceDuration := c.SourceOutNS - c.SourceInNS
	rate := c.EffectivePlaybackRate()
	if sourceDuration <= 0 || rate <= 0 {
		return 0
	}
	return int64(float64(sourceDuration)/rate + 0.5)
}

// EndNS 返回片段在时间轴上的结束位置。
func (c Clip) EndNS() int64 { return c.StartNS + c.DurationNS() }

// NSToSamples 把纳秒时间换算成采样点数。
func NSToSamples(ns int64, sampleRate int) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return ns * int64(sampleRate) / 1_000_000_000
}

// SamplesToNS 把采样点数换算成纳秒时间。
func SamplesToNS(samples int64, sampleRate int) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return samples * 1_000_000_000 / int64(sampleRate)
}

// SecondsToNS 把秒（float64）换算成纳秒。仅用于读取旧的 float64 字段。
func SecondsToNS(sec float64) int64 { return int64(sec * 1_000_000_000) }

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
