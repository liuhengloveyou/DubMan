package model

import "math/big"

// AssetType 区分素材是视频还是音频。
type AssetType string

const (
	AssetVideo AssetType = "video"
	AssetAudio AssetType = "audio"
)

// AudioFormat 描述音频素材的解码参数。
type AudioFormat struct {
	SampleRate int    `json:"sampleRate,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	BitDepth   int    `json:"bitDepth,omitempty"`
	Codec      string `json:"codec,omitempty"`
}

// StreamInfo 保留容器中单条媒体流的原始时间信息。
// 所有时间均从原始 PTS/TimeBase 推导，不能用项目帧率反推。
type StreamInfo struct {
	Index          int    `json:"index"`
	CodecType      string `json:"codecType"`
	Codec          string `json:"codec,omitempty"`
	TimeBaseNum    int64  `json:"timeBaseNum,omitempty"`
	TimeBaseDen    int64  `json:"timeBaseDen,omitempty"`
	StartPTS       int64  `json:"startPts,omitempty"`
	HasStartPTS    bool   `json:"hasStartPts,omitempty"`
	StartTimeNS    int64  `json:"startTimeNs,omitempty"`
	DurationNS     int64  `json:"durationNs,omitempty"`
	FrameRateNum   int64  `json:"frameRateNum,omitempty"`
	FrameRateDen   int64  `json:"frameRateDen,omitempty"`
	AvgFrameRateNum int64 `json:"avgFrameRateNum,omitempty"`
	AvgFrameRateDen int64 `json:"avgFrameRateDen,omitempty"`
	RFrameRateNum   int64 `json:"rFrameRateNum,omitempty"`
	RFrameRateDen   int64 `json:"rFrameRateDen,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	PixelFormat    string `json:"pixelFormat,omitempty"`
	SampleRate     int    `json:"sampleRate,omitempty"`
	BitDepth       int    `json:"bitDepth,omitempty"`
	Channels       int    `json:"channels,omitempty"`
	ChannelLayout  string `json:"channelLayout,omitempty"`
	BitRate        int64  `json:"bitRate,omitempty"`
	Language       string `json:"language,omitempty"`
	Default        bool   `json:"default,omitempty"`
}

// MediaContainer 保存原始容器级信息；与各 StreamInfo 分开，避免把容器时长
// 误当成每条媒体流的时长。
type MediaContainer struct {
	FormatName  string `json:"formatName,omitempty"`
	StartTimeNS int64  `json:"startTimeNs,omitempty"`
	DurationNS  int64  `json:"durationNs,omitempty"`
	FileSize    int64  `json:"fileSize,omitempty"`
}

// MediaTimebase 定义项目时间零点及其与源媒体时间的映射。
// 项目统一使用纳秒；每条流仍保留自己的 PTS 和 TimeBase。
type MediaTimebase struct {
	Unit             string   `json:"unit"`
	OriginNS         int64    `json:"originNs"`
	VideoAssetID     string   `json:"videoAssetId,omitempty"`
	AudioAssetIDs    []string `json:"audioAssetIds,omitempty"`
}

// Derivation 记录素材的派生链。
type Derivation struct {
	SourceAssetID string `json:"sourceAssetId,omitempty"`
	SourceInNS    int64  `json:"sourceInNs,omitempty"`
	SourceOutNS   int64  `json:"sourceOutNs,omitempty"`
	Model         string `json:"model,omitempty"`
	ModelVersion  string `json:"modelVersion,omitempty"`
	Params        string `json:"params,omitempty"`
	TaskID        string `json:"taskId,omitempty"`
}

// AudioInterval is a half-open interval in the decoded audio stream's local time domain.
type AudioInterval struct {
	StartNS int64 `json:"startNs"`
	EndNS   int64 `json:"endNs"`
}

// AudioAnalysis stores reproducible signal-level diagnostics for one source stream.
// Activity intervals are energy candidates, not semantic speech/music classification.
type AudioAnalysis struct {
	AnalyzedAt         int64           `json:"analyzedAt,omitempty"`
	SampleRate         int             `json:"sampleRate,omitempty"`
	Channels           int             `json:"channels,omitempty"`
	SampleFrames       int64           `json:"sampleFrames,omitempty"`
	DurationNS         int64           `json:"durationNs,omitempty"`
	Peak               float64         `json:"peak,omitempty"`
	RMS                float64         `json:"rms,omitempty"`
	PeakDBFS           float64         `json:"peakDbfs,omitempty"`
	RMSDBFS            float64         `json:"rmsDbfs,omitempty"`
	NoiseFloorDBFS     float64         `json:"noiseFloorDbfs,omitempty"`
	ClippedRatio       float64         `json:"clippedRatio,omitempty"`
	SilenceRatio       float64         `json:"silenceRatio,omitempty"`
	ActivityRatio      float64         `json:"activityRatio,omitempty"`
	SilenceIntervals   []AudioInterval `json:"silenceIntervals,omitempty"`
	ActivityIntervals  []AudioInterval `json:"activityIntervals,omitempty"`
	Warnings           []string        `json:"warnings,omitempty"`
}

// Asset 是项目引用的媒体文件或其中一条媒体流。
// 同一个容器可以有一个视频 Asset 和多个音频 Asset；它们共享原始文件路径，
// 但以不同 Stream.Index 标识流，不复制、不修改原始文件。
type Asset struct {
	ID         string       `json:"id"`
	Type       AssetType    `json:"type"`
	Name       string       `json:"name"`
	Path       string       `json:"path"`
	DurationNS int64        `json:"durationNs,omitempty"`
	Stream     StreamInfo   `json:"stream,omitempty"`
	Audio      *AudioFormat `json:"audio,omitempty"`
	FileSize   int64        `json:"fileSize,omitempty"`
	ModTimeNS  int64        `json:"modTimeNs,omitempty"`
	Revision   int64        `json:"revision,omitempty"`
	DerivedFrom *Derivation `json:"derivedFrom,omitempty"`
	Analysis    *AudioAnalysis `json:"analysis,omitempty"`
	CreatedAt  int64        `json:"createdAt,omitempty"`
}

// AudioAsset 报告这是否是一个带有效路径的音频素材。
func (a Asset) AudioAsset() bool { return a.Type == AssetAudio && a.Path != "" }

// SourceTimeNS 将原始流的 PTS 转为纳秒。调用方随后减去 MediaTimebase.OriginNS
// 即得到项目时间。无效 time_base 返回 false，不进行近似猜测。
func (s StreamInfo) SourceTimeNS(pts int64) (int64, bool) {
	if s.TimeBaseNum <= 0 || s.TimeBaseDen <= 0 {
		return 0, false
	}
	// 拆分整数与余数，避免 pts * numerator * 1e9 的中间溢出。
	// big.Int 保证极端长素材和非标准 time_base 仍然精确。
	n := new(big.Int).SetInt64(pts)
	n.Mul(n, big.NewInt(s.TimeBaseNum))
	n.Mul(n, big.NewInt(1_000_000_000))
	d := big.NewInt(s.TimeBaseDen)
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(n, d, r)
	absRem := new(big.Int).Abs(new(big.Int).Set(r))
	absRem.Lsh(absRem, 1)
	if absRem.Cmp(d) >= 0 {
		if n.Sign() >= 0 {
			q.Add(q, big.NewInt(1))
		} else {
			q.Sub(q, big.NewInt(1))
		}
	}
	if !q.IsInt64() { return 0, false }
	return q.Int64(), true
}

// ProjectTimeNS 将原始流 PTS 映射到项目统一时间。
func (s StreamInfo) ProjectTimeNS(pts, originNS int64) (int64, bool) {
	sourceNS, ok := s.SourceTimeNS(pts)
	if !ok {
		return 0, false
	}
	projectNS := new(big.Int).Sub(big.NewInt(sourceNS), big.NewInt(originNS))
	if !projectNS.IsInt64() {
		return 0, false
	}
	return projectNS.Int64(), true
}

// ProjectTimeToPTS 将项目纳秒时间反算为源流 PTS，采用最近整数刻度。
func (s StreamInfo) ProjectTimeToPTS(projectNS, originNS int64) (int64, bool) {
	if s.TimeBaseNum <= 0 || s.TimeBaseDen <= 0 {
		return 0, false
	}
	n := new(big.Int).SetInt64(projectNS)
	n.Add(n, big.NewInt(originNS))
	n.Mul(n, big.NewInt(s.TimeBaseDen))
	d := new(big.Int).Mul(big.NewInt(s.TimeBaseNum), big.NewInt(1_000_000_000))
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(n, d, rem)
	absRem := new(big.Int).Abs(new(big.Int).Set(rem))
	absRem.Lsh(absRem, 1)
	absDen := new(big.Int).Abs(new(big.Int).Set(d))
	if absRem.Cmp(absDen) >= 0 {
		if n.Sign() >= 0 {
			q.Add(q, big.NewInt(1))
		} else {
			q.Sub(q, big.NewInt(1))
		}
	}
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}
 
// ProjectTimeToSample 将项目时间换算为该音频流内的采样帧位置。
// 采样位置相对于流起点，而不是相对于容器起点；流开始前返回 false。
func (s StreamInfo) ProjectTimeToSample(projectNS, originNS int64) (int64, bool) {
	if s.CodecType != "audio" || s.SampleRate <= 0 {
		return 0, false
	}
	sourceNS := new(big.Int).Add(big.NewInt(projectNS), big.NewInt(originNS))
	sourceNS.Sub(sourceNS, big.NewInt(s.StartTimeNS))
	if sourceNS.Sign() < 0 {
		return 0, false
	}
	sourceNS.Mul(sourceNS, big.NewInt(int64(s.SampleRate)))
	den := big.NewInt(1_000_000_000)
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(sourceNS, den, rem)
	if rem.Lsh(rem, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}

// SampleToProjectTimeNS 将音频流内的采样帧位置换算为项目纳秒时间。
func (s StreamInfo) SampleToProjectTimeNS(sample, originNS int64) (int64, bool) {
	if s.CodecType != "audio" || s.SampleRate <= 0 || sample < 0 {
		return 0, false
	}
	n := new(big.Int).Mul(big.NewInt(sample), big.NewInt(1_000_000_000))
	d := big.NewInt(int64(s.SampleRate))
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(n, d, rem)
	if rem.Lsh(rem, 1).Cmp(d) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	q.Add(q, big.NewInt(s.StartTimeNS))
	q.Sub(q, big.NewInt(originNS))
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}
