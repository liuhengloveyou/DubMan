package media

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"time"

	"github.com/egoist/mygo/audio"
)

// AudioInterval is a half-open interval in the decoded stream's local time domain.
type AudioInterval struct {
	StartNS int64
	EndNS   int64
}

// AudioAnalysis contains signal-level diagnostics. ActivityIntervals are energy
// candidates only; they are not semantic speech/music/environment classification.
type AudioAnalysis struct {
	SampleRate       int
	Channels         int
	SampleFrames     int64
	DurationNS       int64
	Peak             float64
	RMS              float64
	PeakDBFS         float64
	RMSDBFS          float64
	NoiseFloorDBFS   float64
	ClippedRatio     float64
	SilenceRatio     float64
	ActivityRatio    float64
	SilenceIntervals []AudioInterval
	ActivityIntervals []AudioInterval
	Warnings         []string
}

type analysisWindow struct {
	startFrame int64
	endFrame   int64
	rms        float64
	peak       float64
}

// AnalyzeAudioFile decodes an audio file and calculates levels, clipping, silence,
// a rough noise floor, and energy-activity intervals. It does not modify the file.
func AnalyzeAudioFile(path string) (AudioAnalysis, error) {
	var report AudioAnalysis
	f, err := os.Open(path)
	if err != nil {
		return report, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return report, fmt.Errorf("无法解码待分析音频：%w", err)
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels <= 0 || rate <= 0 {
		return report, errors.New("音频采样率或声道数无效")
	}
	windowFrames := max(rate/50, 1) // 20ms
	buf := make([]float32, windowFrames*channels)
	var windows []analysisWindow
	var sumSquares, peak float64
	var clipped, silentSamples, totalSamples int64
	var frameCursor int64
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return report, errors.New("音频解码器返回不完整采样帧")
		}
		frames := n / channels
		for base := 0; base < n; base += channels {
			var frameSquare float64
			for ch := 0; ch < channels; ch++ {
				v := float64(buf[base+ch])
				if math.IsNaN(v) || math.IsInf(v, 0) { v = 0 }
				abs := math.Abs(v)
				if abs > peak { peak = abs }
				if abs >= 0.999 { clipped++ }
				if abs < 0.001 { silentSamples++ }
				sumSquares += v * v
				frameSquare += v * v
				totalSamples++
			}
			_ = frameSquare
		}
		// Build time windows from the interleaved decoder output.
		for frame := 0; frame < frames; {
			take := min(windowFrames, frames-frame)
			var windowSquare, windowPeak float64
			for j := frame; j < frame+take; j++ {
				for ch := 0; ch < channels; ch++ {
					v := math.Abs(float64(buf[j*channels+ch]))
					windowSquare += v * v
					if v > windowPeak { windowPeak = v }
				}
			}
			sampleCount := take * channels
			windows = append(windows, analysisWindow{
				startFrame: frameCursor + int64(frame),
				endFrame: frameCursor + int64(frame+take),
				rms: math.Sqrt(windowSquare / float64(sampleCount)),
				peak: windowPeak,
			})
			frame += take
		}
		frameCursor += int64(frames)
		if readErr != nil {
			if errors.Is(readErr, io.EOF) { break }
			return report, readErr
		}
		if n == 0 { return report, errors.New("音频解码器没有推进") }
	}
	if frameCursor == 0 || totalSamples == 0 {
		return report, errors.New("音频没有可分析的采样数据")
	}
	rms := math.Sqrt(sumSquares / float64(totalSamples))
	db := func(v float64) float64 {
		if v <= 0 { return -120 }
		return 20 * math.Log10(v)
	}
	report = AudioAnalysis{
		SampleRate: rate, Channels: channels, SampleFrames: frameCursor,
		DurationNS: (frameCursor/int64(rate))*int64(time.Second) + (frameCursor%int64(rate))*int64(time.Second)/int64(rate),
		Peak: peak, RMS: rms, PeakDBFS: db(peak), RMSDBFS: db(rms),
		ClippedRatio: float64(clipped) / float64(totalSamples),
		SilenceRatio: float64(silentSamples) / float64(totalSamples),
	}
	levels := make([]float64, 0, len(windows))
	for _, w := range windows { levels = append(levels, db(w.rms)) }
	sort.Float64s(levels)
	noiseFloor := levels[len(levels)/5]
	report.NoiseFloorDBFS = noiseFloor
	activityThreshold := math.Max(noiseFloor+10, -42)
	var activeFrames, silenceFrames int64
	var activeStart, silenceStart int64 = -1, -1
	closeInterval := func(start *int64, end int64, dst *[]AudioInterval, minFrames int64) {
		if *start >= 0 && end-*start >= minFrames {
			*dst = append(*dst, AudioInterval{
				StartNS: *start * int64(time.Second) / int64(rate),
				EndNS: end * int64(time.Second) / int64(rate),
			})
		}
		*start = -1
	}
	for i, w := range windows {
		active := db(w.rms) >= activityThreshold
		silent := db(w.rms) <= -55
		if active {
			activeFrames += w.endFrame - w.startFrame
			if activeStart < 0 { activeStart = w.startFrame }
		} else if activeStart >= 0 {
			closeInterval(&activeStart, w.startFrame, &report.ActivityIntervals, int64(rate)/10)
		}
		if silent {
			silenceFrames += w.endFrame - w.startFrame
			if silenceStart < 0 { silenceStart = w.startFrame }
		} else if silenceStart >= 0 {
			closeInterval(&silenceStart, w.startFrame, &report.SilenceIntervals, int64(rate)/10)
		}
		// Bridge one short non-active window to avoid fragmenting breaths and pauses.
		if i == len(windows)-1 {
			closeInterval(&activeStart, w.endFrame, &report.ActivityIntervals, int64(rate)/10)
			closeInterval(&silenceStart, w.endFrame, &report.SilenceIntervals, int64(rate)/10)
		}
	}
	report.ActivityRatio = float64(activeFrames) / float64(frameCursor)
	report.SilenceRatio = float64(silenceFrames) / float64(frameCursor)
	if report.ClippedRatio > 0.001 { report.Warnings = append(report.Warnings, "音频存在削波失真") }
	if report.RMSDBFS < -45 { report.Warnings = append(report.Warnings, "整体音量偏低") }
	if report.SilenceRatio > 0.6 { report.Warnings = append(report.Warnings, "静音区间较多") }
	report.Warnings = append(report.Warnings, "活动区间依据能量阈值估算，不代表人声识别或声音事件分类")
	return report, nil
}
