package model

import (
	"fmt"
	"path/filepath"
	"strings"
)

// 数据模型：项目 → 说话人 / 台词；声音库独立存在。

type Voice struct {
	ID         string
	Name       string
	Desc       string
	Lang       string
	Color      int
	Created    string
	SamplePath string
	SampleText string
	Peaks      []Peak
}

type Peak struct {
	Min float32
	Max float32
}

type Speaker struct {
	ID      string
	Name    string
	Color   int
	VoiceID string // 已分配的声音，"" 表示还没选
}

// 台词状态。
const (
	TakePending = iota
	TakeWorking
	TakeReady
	TakeFailed
)

// Line 区分源对白时间与新配音目标时间。Start/End 是源视频时间（秒）。
type Line struct {
	ID            int
	SpeakerID     string
	Text          string
	Start         float64
	End           float64
	TargetStartNS int64
	TargetEndNS   int64
	Takes         []Take
	ActiveTakeID  string
	Status        int
	// Confidence 是识别模型给出的句级置信度（0–1）；0 表示模型未提供。
	// 只用于 UI 提示哪些句子需要重点校对，不参与任何自动决策。
	Confidence float64
	// Overlapped 表示识别时该句区间与其他说话人重叠——多人同时说话，
	// 说话人归属可能不可靠，用户应重点确认人物。
	Overlapped bool
}

// Take 是一次独立生成结果；重新生成追加记录，不覆盖历史素材。
type Take struct {
	ID        string  `json:"id"`
	VoiceID   string  `json:"voiceId"`
	ModelID   string  `json:"modelId"`
	Path      string  `json:"path"`
	Duration  float64 `json:"duration"`
	Signature string  `json:"signature"`
	Text      string  `json:"text"`
	Status    int     `json:"status"`
	Error     string  `json:"error,omitempty"`
	Stale     bool    `json:"stale,omitempty"`
	CreatedAt string  `json:"createdAt"`
}

// DubVersion 是整个项目的一次完整配音版本，可同时包含多个 Speaker。
type DubVersion struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	CreatedAt string           `json:"createdAt"`
	Lines     []DubVersionLine `json:"lines"`
	Timeline  Timeline         `json:"timeline"`
}

type DubVersionLine struct {
	LineID        int    `json:"lineId"`
	SpeakerID     string `json:"speakerId"`
	Text          string `json:"text"`
	TargetStartNS int64  `json:"targetStartNs"`
	TargetEndNS   int64  `json:"targetEndNs"`
	TakeID        string `json:"takeId"`
}

// 对齐级别（方案 §7.4）。空字符串表示未经对齐流程的旧数据。
const (
	AlignL0       = "L0"  // 原速放置，句尾留白
	AlignL1       = "L1"  // 逐句跟随原片语速：保音高变速填满原片该句区间
	AlignL2       = "L2"  // 区间内放不下：钳到变速带上限 + 裁首尾静音，收进区间
	AlignL2F      = "L2F" // 仍放不下：用硬上限内的保音高变速压进台词区间
	AlignL3       = "L3"  // 顶到变速上限仍放不下：保留完整语音并标记越界
	AlignDisabled = ""    // 对齐未启用，仅判定
)

// AlignmentSchema 是对齐记录的算法版本。语义变更（分级、裁剪、上下限）
// 必须递增它：旧记录不能被当作新算法结果复用，必须重算。
const AlignmentSchema = 4

// AlignmentRecord 是一次配音时长对齐的完整记录（方案 §7.4）。
// 记录必须可复现（相同输入得到相同结果）且可撤销（回退到原始素材）。
type AlignmentRecord struct {
	LineID        int    `json:"lineId"`
	AssetID       string `json:"assetId"`
	TargetStartNS int64  `json:"targetStartNS"`
	TargetEndNS   int64  `json:"targetEndNS"`
	// LimitNS 是旧算法记录的「可占用上限」（下一句起点 − 保护间隔，
	// 且不超过节目末尾）；新算法不再占用句间停顿，该字段仅保留用于
	// 历史记录与冲突提示。
	LimitNS int64   `json:"limitNS"`
	Level   string  `json:"level"`
	Rate    float64 `json:"rate"`
	// Schema 记录生成这条记录的对齐算法版本；0 是旧算法。
	Schema int `json:"schema"`
	// PauseTrimInNS / PauseTrimOutNS 是从素材头 / 尾裁掉的纯静音量。
	PauseTrimInNS  int64 `json:"pauseTrimInNS"`
	PauseTrimOutNS int64 `json:"pauseTrimOutNS"`
	// SourceDurationNS 是对齐前的原始音频时长；回退时以它为准。
	SourceDurationNS int64 `json:"sourceDurationNS"`
	// SpeechDurationNS 是裁掉首尾静音后的语音时长（素材时间域）。
	SpeechDurationNS int64 `json:"speechDurationNS"`
	// ResultStartNS / ResultDurationNS 是对齐后 Clip 的摆放。
	ResultStartNS    int64 `json:"resultStartNS"`
	ResultDurationNS int64 `json:"resultDurationNS"`
	// SpillNS 是越过台词区间结束时间的部分；只有 L0 容差内的极小溢出
	// 会非零，L2F 起都严格收在台词区间内。
	SpillNS int64 `json:"spillNS"`
	// OverflowNS 是越过台词区间、会与后一句重叠的部分；>0 即 L3。
	OverflowNS int64 `json:"overflowNS"`
}

// ProjectSettings 定义时间轴与导出的项目级默认规格，不改变源素材自身的流参数。
type ProjectSettings struct {
	Width           int   `json:"width,omitempty"`
	Height          int   `json:"height,omitempty"`
	FrameRateNum    int64 `json:"frameRateNum,omitempty"`
	FrameRateDen    int64 `json:"frameRateDen,omitempty"`
	AudioSampleRate int   `json:"audioSampleRate,omitempty"`
	// RecognizeAudioAssetID 是用户指定的识别音轨；空表示用容器 Default 流。
	RecognizeAudioAssetID string `json:"recognizeAudioAssetId,omitempty"`
}

type Project struct {
	ID                 string
	Name               string
	Video              string
	VideoPath          string
	Duration           float64
	Updated            string
	Settings           ProjectSettings
	Speakers           []Speaker
	Lines              []Line
	DubVersions        []DubVersion
	ActiveDubVersionID string
	Exported           bool
	ExportPath         string
	// AudioTracks 是每次生成后合成的配音音轨版本；原声不算在内。
	// File 是与项目时长相同的混音 WAV 路径，可整条试听或删除。
	// 迁移兼容字段：新数据模型稳定后可移除，播放/导出改以 Timeline 为准。
	AudioTracks []AudioTrack

	// Timeline 是媒体播放与混音的唯一数据来源；Lines 继续承担台词业务数据，
	// 两者通过 ID 关联，而不是互相替代。
	Timeline Timeline
	// Assets 是项目引用的全部媒体素材（原视频、每条原始音轨、配音等）。
	Assets []Asset
	// Container 保存原始文件的容器级探测结果。
	Container MediaContainer
	// Timebase 将项目纳秒时间映射到每条源媒体流的 PTS。
	Timebase MediaTimebase
	// MediaProbeStatus 为 probing / ready / failed；旧项目为空。
	MediaProbeStatus string
	MediaProbeError  string
	// Alignments 是逐句配音的时长对齐记录（方案 §7.4），每句保留最新一次。
	Alignments []AlignmentRecord
}

// AlignmentFor 返回某句台词最新的对齐记录。
func (p Project) AlignmentFor(lineID int) (AlignmentRecord, bool) {
	for _, r := range p.Alignments {
		if r.LineID == lineID {
			return r, true
		}
	}
	return AlignmentRecord{}, false
}

// SetAlignment 写入或覆盖某句台词的对齐记录。
func (p *Project) SetAlignment(r AlignmentRecord) {
	for i := range p.Alignments {
		if p.Alignments[i].LineID == r.LineID {
			p.Alignments[i] = r
			return
		}
	}
	p.Alignments = append(p.Alignments, r)
}

// AssetByID 按 ID 查找素材。
func (p Project) AssetByID(id string) (Asset, bool) {
	for _, a := range p.Assets {
		if a.ID == id {
			return a, true
		}
	}
	return Asset{}, false
}

// AudioTrack 是一条已合成的配音音轨：一次生成产生一条新版本。
type AudioTrack struct {
	ID        string
	Name      string
	File      string
	Created   string
	SpeakerID string // 这条音轨属于哪个说话人；旧的没有这个字段
}

func (p Project) Speaker(id string) (Speaker, bool) {
	for _, sp := range p.Speakers {
		if sp.ID == id {
			return sp, true
		}
	}
	return Speaker{}, false
}

func (p Project) LineByID(id int) (Line, bool) {
	for _, ln := range p.Lines {
		if ln.ID == id {
			return ln, true
		}
	}
	return Line{}, false
}

func (p Project) ReadyLines() int {
	n := 0
	for _, ln := range p.Lines {
		if _, ok := ln.ActiveTake(); ok {
			n++
		}
	}
	return n
}

// EnsureTargetRange 初始化新台词的目标窗口；一旦显式设置，就不再跟随源对白时间变化。
func (ln *Line) EnsureTargetRange() {
	if ln.TargetEndNS <= ln.TargetStartNS {
		ln.TargetStartNS = SecondsToNS(ln.Start)
		ln.TargetEndNS = SecondsToNS(ln.End)
	}
}

// ActiveTake 返回当前选中的有效候选音频。
func (ln Line) ActiveTake() (Take, bool) {
	for _, take := range ln.Takes {
		if take.ID == ln.ActiveTakeID && take.Status == TakeReady && take.Path != "" && !take.Stale {
			return take, true
		}
	}
	return Take{}, false
}

// LatestTakeError 返回最近一次生成失败的原因。
func (ln Line) LatestTakeError() string {
	for i := len(ln.Takes) - 1; i >= 0; i-- {
		if ln.Takes[i].Status == TakeFailed && ln.Takes[i].Error != "" {
			return ln.Takes[i].Error
		}
	}
	return ""
}

// SelectTake 只改变活动候选，不修改其他 Take。
func (ln *Line) SelectTake(id string) bool {
	for _, take := range ln.Takes {
		if take.ID == id && take.Status == TakeReady && take.Path != "" && !take.Stale {
			ln.ActiveTakeID, ln.Status = id, TakeReady
			return true
		}
	}
	return false
}

func (p Project) VoicedSpeakers() int {
	n := 0
	for _, sp := range p.Speakers {
		if sp.VoiceID != "" {
			n++
		}
	}
	return n
}

// progress 是配音完成度，0–1。
func (p Project) Progress() float64 {
	if len(p.Lines) == 0 {
		return 0
	}
	return float64(p.ReadyLines()) / float64(len(p.Lines))
}

func (p Project) AllVoiced() bool {
	return len(p.Speakers) > 0 && p.VoicedSpeakers() == len(p.Speakers)
}

func (p Project) AllReady() bool {
	return len(p.Lines) > 0 && p.ReadyLines() == len(p.Lines)
}

// Dub 是「视频改音色」的一个任务：一个视频 + 一个声音 + 按时间切好的段。
type Dub struct {
	ID         string
	Video      string
	VideoPath  string
	Duration   float64
	VoiceID    string
	ModelID    string
	Segments   []DubSegment
	TrackPath  string // 拼回后的整条换声音轨，完成前为空
	Exported   bool
	ExportPath string
	Updated    string
}

// DubSegment 是一段待换声的原音轨切片。
type DubSegment struct {
	ID           int
	Start        float64
	End          float64
	Status       int // takePending / takeWorking / takeReady / takeFailed
	TakePath     string
	TakeDuration float64
	TakeError    string
}

func (d Dub) ReadySegments() int {
	n := 0
	for _, seg := range d.Segments {
		if seg.Status == TakeReady {
			n++
		}
	}
	return n
}

func (d Dub) AllReady() bool {
	return len(d.Segments) > 0 && d.ReadySegments() == len(d.Segments)
}

func (d Dub) WorkingSegments() int {
	n := 0
	for _, seg := range d.Segments {
		if seg.Status == TakeWorking {
			n++
		}
	}
	return n
}

func FmtClock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	whole := int(sec)
	return fmt.Sprintf("%d:%02d", whole/60, whole%60)
}

func FmtDuration(sec float64) string { return FmtClock(sec) }

func TitleOf(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	name = strings.ReplaceAll(name, "_", " ")
	name = strings.ReplaceAll(name, "-", " ")
	if name == "" {
		return "未命名项目"
	}
	return name
}

func ImportedProject(path, id string) Project {
	name := TitleOf(path)
	return Project{
		ID: id, Name: name, Video: filepath.Base(path), VideoPath: path,
		Updated: "刚刚", Speakers: []Speaker{}, Lines: []Line{},
	}
}
