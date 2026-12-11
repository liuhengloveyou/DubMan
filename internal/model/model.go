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

type Line struct {
	ID           int
	SpeakerID    string
	Text         string
	Start        float64
	End          float64
	Status       int
	TakeVoice    string // 已生成那一条用的声音
	TakePath     string
	TakeDuration float64
	TakeError    string
	TakeSig      string // 生成这条音频时的输入签名（文本+声音+模型）；没变的句子可以复用
}

type Project struct {
	ID         string
	Name       string
	Video      string
	VideoPath  string
	Duration   float64
	Updated    string
	Speakers   []Speaker
	Lines      []Line
	Exported   bool
	ExportPath string
	// AudioTracks 是每次生成后合成的配音音轨版本；原声不算在内。
	// File 是与项目时长相同的混音 WAV 路径，可整条试听或删除。
	AudioTracks []AudioTrack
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
		if ln.Status == TakeReady {
			n++
		}
	}
	return n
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
