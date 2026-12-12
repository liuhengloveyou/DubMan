// 视频改音色的音轨处理：把整条音轨切成固定时长的段，换声后按原时间戳拼回。
package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/egoist/mygo/audio"
)

// TrackSegment 是从原音轨切出来的一段：时间与切片文件一一对应。
type TrackSegment struct {
	Index int
	Start float64 // 秒
	End   float64
	Path  string

	// 采样点位置（相对原音轨），避免只靠浮点秒数定位产生边界误差。
	StartSample int64
	EndSample   int64
}

// SegmentConfig 描述换声分段的目标时长、最大时长与上下文重叠。
// 不同 VC 模型对单次输入长度有不同限制，通过配置而非写死常量适配。
type SegmentConfig struct {
	TargetDuration time.Duration
	MaxDuration    time.Duration
	Overlap        time.Duration
}

// DefaultSegmentConfig 返回与旧行为一致的配置（30 秒分段、无重叠）。
func DefaultSegmentConfig() SegmentConfig {
	return SegmentConfig{TargetDuration: 30 * time.Second, MaxDuration: 30 * time.Second}
}

// Normalize 修正配置中的非法值：目标时长必须为正，最大时长不小于目标，
// 重叠不超过目标时长的一半（避免段间过度重复）。
func (c SegmentConfig) Normalize() SegmentConfig {
	if c.TargetDuration <= 0 {
		c.TargetDuration = 30 * time.Second
	}
	if c.MaxDuration < c.TargetDuration {
		c.MaxDuration = c.TargetDuration
	}
	if c.Overlap < 0 {
		c.Overlap = 0
	}
	if c.Overlap > c.TargetDuration/2 {
		c.Overlap = c.TargetDuration / 2
	}
	return c
}

// TrackPart 是拼回整轨时的一段换声结果：放到它的 Start 位置。
type TrackPart struct {
	Start float64
	Path  string
}

// SplitTrack 把 src 的音轨解码成单声道 16-bit WAV，按 segLen 秒切段写入 dir。
// 最后一段可能不足 segLen；segLen <= 0 返回错误。onProgress 报已切到的秒数。
func (s *Service) SplitTrack(src, dir string, segLen float64, onProgress func(done, total float64)) ([]TrackSegment, error) {
	if segLen <= 0 {
		return nil, errors.New("分段时长必须大于 0")
	}
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return nil, fmt.Errorf("无法解码视频音轨: %w", err)
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels < 1 || rate < 1 {
		return nil, errors.New("视频音轨没有有效采样率或声道")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	buf := make([]float32, 8192/channels*channels)
	pcm := make([]byte, len(buf)/channels*2)
	total := d.Len()
	if total > 0 {
		total = int64(math.Ceil(float64(total)/float64(rate)*100) / 100)
	}

	var segments []TrackSegment
	var frames int64 // 已解码的总帧数
	segFrames := int64(segLen * float64(rate))
	if segFrames < 1 {
		segFrames = 1
	}
	// 一个段 = 一个 WAV：先写占位头，段写满时补真实头。
	index := 0
	segFramesWritten := int64(0)
	segDataBytes := uint64(0)
	var out *os.File
	var outPath string
	var segStartFrame int64 // 当前段起始采样点（相对原音轨）
	var writtenTotal int64  // 累计写入整轨的采样点数
	openSegment := func() error {
		outPath = filepath.Join(dir, fmt.Sprintf("seg-%03d.wav", index))
		f, err := os.Create(outPath + ".partial")
		if err != nil {
			return err
		}
		if _, err := f.Write(make([]byte, 44)); err != nil {
			_ = f.Close()
			_ = os.Remove(outPath + ".partial")
			return err
		}
		out, segFramesWritten, segDataBytes = f, 0, 0
		segStartFrame = writtenTotal
		return nil
	}
	closeSegment := func() error {
		if out == nil {
			return nil
		}
		header := wavHeader(rate, segDataBytes)
		if _, err := out.Seek(0, 0); err != nil {
			_ = out.Close()
			return err
		}
		if _, err := out.Write(header); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		out = nil
		if err := os.Rename(outPath+".partial", outPath); err != nil {
			return err
		}
		start := float64(index) * segLen
		end := start + float64(segFramesWritten)/float64(rate)
		segments = append(segments, TrackSegment{
			Index: index, Start: start, End: end, Path: outPath,
			StartSample: segStartFrame, EndSample: segStartFrame + segFramesWritten,
		})
		index++
		return nil
	}
	defer func() {
		if out != nil {
			_ = out.Close()
			_ = os.Remove(outPath + ".partial")
		}
	}()

	if err := openSegment(); err != nil {
		return nil, err
	}
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return nil, errors.New("视频音轨解码器返回不完整帧")
		}
		pcmSamples := 0
		for i := 0; i < n; i += channels {
			sample := float64(buf[i])
			if channels > 1 {
				sample = (sample + float64(buf[i+1])) / 2
			}
			if math.IsNaN(sample) || math.IsInf(sample, 0) {
				sample = 0
			}
			binary.LittleEndian.PutUint16(pcm[pcmSamples*2:], uint16(pcm16(sample)))
			pcmSamples++
			frames++
		}
		// 一次 Read 可能跨段：按段边界分批写出；segFramesWritten 只在这里累计。
		writtenInChunk := 0
		for writtenInChunk < pcmSamples {
			if segFramesWritten >= segFrames {
				if err := closeSegment(); err != nil {
					return nil, err
				}
				if err := openSegment(); err != nil {
					return nil, err
				}
			}
			size := min(pcmSamples-writtenInChunk, int(segFrames-segFramesWritten))
			if _, err := out.Write(pcm[writtenInChunk*2 : (writtenInChunk+size)*2]); err != nil {
				return nil, err
			}
			segDataBytes += uint64(size) * 2 // 16-bit 单声道：每帧 2 字节
			segFramesWritten += int64(size)
			writtenTotal += int64(size)
			writtenInChunk += size
		}
		if onProgress != nil && total > 0 {
			done := float64(frames) / float64(rate)
			onProgress(min(done, float64(total)), float64(total))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	if frames == 0 {
		return nil, errors.New("这个视频没有可处理的音轨")
	}
	if err := closeSegment(); err != nil {
		return nil, err
	}
	return segments, nil
}

// AssembleTrack 把换声后的段按 Start 放回一条 [0, total) 的整轨：
// 段与段之间是静音；段超出下一段起点或整轨末尾时返回错误，不截断。
// 重叠由调用方明确处理；每段首尾做 10ms 淡入淡出避免咔哒声。
// 输出采样率取第一段的采样率，段间采样率不一致视为错误。
// 段文件逐个流式读取，不会整轨载入内存。返回时长与整轨波形峰值。
func (s *Service) AssembleTrack(out string, total float64, parts []TrackPart, onProgress func(done, total float64)) (time.Duration, []Peak, error) {
	if total <= 0 {
		return 0, nil, errors.New("视频时长无效")
	}
	if len(parts) == 0 {
		return 0, nil, errors.New("没有可拼回的换声片段")
	}
	sorted := append([]TrackPart(nil), parts...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })

	rate := 0
	for _, part := range sorted {
		r, err := wavRate(part.Path)
		if err != nil {
			return 0, nil, fmt.Errorf("读取换声片段失败: %w", err)
		}
		if rate == 0 {
			rate = r
		} else if r != rate {
			return 0, nil, fmt.Errorf("换声片段采样率不一致（%d 与 %d），无法拼接", rate, r)
		}
	}
	if rate == 0 {
		return 0, nil, errors.New("换声片段都是空的")
	}

	totalFrames := int64(math.Round(total * float64(rate)))
	fadeFrames := int64(float64(rate) * 0.010) // 10ms
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return 0, nil, err
	}
	tmp := out + ".partial"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, nil, err
	}
	success := false
	defer func() {
		if !success {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(make([]byte, 44)); err != nil {
		return 0, nil, err
	}

	writer := &trackWriter{f: f, rate: rate, total: totalFrames}
	var peaks []Peak
	frames := int64(0)
	for i, part := range sorted {
		startFrame := int64(math.Round(part.Start * float64(rate)))
		if startFrame >= totalFrames {
			break
		}
		if startFrame > frames {
			// 段之间补静音。
			n, err := writer.writeSilence(startFrame - frames)
			if err != nil {
				return 0, nil, err
			}
			peaks = append(peaks, writer.takePeaks()...)
			frames += n
		}
		slot := totalFrames - frames
		if i+1 < len(sorted) {
			nextStart := int64(math.Round(sorted[i+1].Start * float64(rate)))
			if nextStart > frames {
				slot = min(slot, nextStart-frames)
			}
		}
		n, err := writer.copyPart(part.Path, slot, fadeFrames)
		if err != nil {
			return 0, nil, err
		}
		peaks = append(peaks, writer.takePeaks()...)
		frames += n
		if onProgress != nil {
			onProgress(min(float64(frames)/float64(rate), total), total)
		}
	}
	if frames < totalFrames {
		if _, err := writer.writeSilence(totalFrames - frames); err != nil {
			return 0, nil, err
		}
		peaks = append(peaks, writer.takePeaks()...)
		frames = totalFrames
	}

	header := wavHeader(rate, writer.dataBytes)
	if _, err := f.Seek(0, 0); err != nil {
		return 0, nil, err
	}
	if _, err := f.Write(header); err != nil {
		return 0, nil, err
	}
	if err := f.Sync(); err != nil {
		return 0, nil, err
	}
	if err := f.Close(); err != nil {
		return 0, nil, err
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, nil, err
	}
	success = true
	return time.Duration(float64(frames) / float64(rate) * float64(time.Second)), peaks, nil
}

// trackWriter 流式写整轨 WAV，同时累计波形峰值。
type trackWriter struct {
	f         *os.File
	rate      int
	total     int64
	dataBytes uint64
	pending   []Peak
	current   Peak
	count     int64
}

const peakFramesPer = 100 // 每秒 100 个峰值点

func (w *trackWriter) writeSample(sample float32) error {
	var pcm [2]byte
	binary.LittleEndian.PutUint16(pcm[:], uint16(pcm16(float64(sample))))
	if _, err := w.f.Write(pcm[:]); err != nil {
		return err
	}
	w.dataBytes += 2
	w.current.Min = min(w.current.Min, sample)
	w.current.Max = max(w.current.Max, sample)
	w.count++
	if w.count >= int64(w.rate/peakFramesPer) {
		w.pending = append(w.pending, w.current)
		w.current, w.count = Peak{Min: 1, Max: -1}, 0
	}
	return nil
}

func (w *trackWriter) takePeaks() []Peak {
	if len(w.pending) == 0 {
		return nil
	}
	out := w.pending
	w.pending = nil
	return out
}

func (w *trackWriter) writeSilence(n int64) (int64, error) {
	chunk := make([]float32, min(n, int64(w.rate)))
	var written int64
	for written < n {
		size := min(n-written, int64(len(chunk)))
		for i := int64(0); i < size; i++ {
			if err := w.writeSample(0); err != nil {
				return written, err
			}
		}
		written += size
	}
	return written, nil
}

// copyPart 把一段换声 WAV 流式写进整轨；若超过可用区间则报错，不截断。首尾 10ms 淡入淡出。
func (w *trackWriter) copyPart(path string, slot int64, fade int64) (int64, error) {
	in, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return 0, fmt.Errorf("无法解码换声片段: %w", err)
	}
	channels := d.Channels()
	if channels < 1 {
		return 0, errors.New("换声片段没有有效声道")
	}
	total, _ := d.Len(), d.SampleRate()
	if total < 0 {
		total = 0
	}
	// 片段比当前可用区间长时不能静默截断。调用方必须调整时间轴，
	// 或显式执行保音高时长适配后再交给拼接器。
	if total > slot {
		return 0, fmt.Errorf("换声片段 %s 长度超过可用区间：%d > %d samples；拒绝截断", filepath.Base(path), total, slot)
	}
	buf := make([]float32, 8192/channels*channels)
	written := int64(0)
	for written < slot {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return written, errors.New("换声片段解码器返回不完整帧")
		}
		for i := 0; i < n && written < slot; i += channels {
			sample := buf[i]
			if channels > 1 {
				sample = (sample + buf[i+1]) / 2
			}
			if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
				sample = 0
			}
			// 首尾 10ms 淡入淡出；srcIndex 相对段内起点。
			if written < fade {
				sample *= float32(written) / float32(fade)
			} else if remaining := min(total, slot) - written; remaining <= fade {
				sample *= float32(max(remaining-1, 0)) / float32(fade)
			}
			if err := w.writeSample(sample); err != nil {
				return written, err
			}
			written++
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return written, readErr
		}
		if n == 0 {
			return written, io.ErrNoProgress
		}
	}
	return written, nil
}

// wavRate 只读文件头拿采样率，不解码数据。
func wavRate(path string) (int, error) {
	in, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return 0, err
	}
	if d.SampleRate() < 1 {
		return 0, errors.New("音频没有有效采样率")
	}
	return d.SampleRate(), nil
}
