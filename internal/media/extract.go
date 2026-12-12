package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/audio"
)

// ExtractAudio 把视频（或任意音视频文件）解码成单声道 16-bit WAV。
// 语音识别模型通常要求 16 kHz；targetRate <= 0 时按 16000 处理。
// 采样率不一致时用线性插值重采样，避免把 48 kHz 的原始音轨直接喂给模型。
func (s *Service) ExtractAudio(src, out string, targetRate int) (float64, error) {
	if targetRate <= 0 {
		targetRate = 16000
	}
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return 0, fmt.Errorf("无法解码视频音轨: %w", err)
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels < 1 || rate < 1 {
		return 0, errors.New("视频音轨没有有效采样率或声道")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return 0, err
	}
	tmp := out + ".partial"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	success := false
	defer func() {
		if !success {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(make([]byte, 44)); err != nil {
		return 0, err
	}

	buf := make([]float32, 8192/channels*channels)
	pcm := make([]byte, 2)
	ratio := float64(rate) / float64(targetRate)
	// 线性插值状态：prev 是上一帧的取值，next 是下一个输出帧在源采样点上的
	// 位置（以帧为单位）。跨 Read 边界时状态自然延续。
	var prev float32
	prevValid := false
	var index int64 // 刚读入的源采样点下标
	next := 0.0
	var outFrames int64
	var dataBytes uint64
	writeSample := func(sample float64) error {
		binary.LittleEndian.PutUint16(pcm, uint16(pcm16(sample)))
		if err := writeAll(f, pcm); err != nil {
			return err
		}
		dataBytes += 2
		outFrames++
		return nil
	}
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return 0, errors.New("音频解码器返回不完整帧")
		}
		for i := 0; i < n; i += channels {
			sample := float64(buf[i])
			if channels > 1 {
				sample = (sample + float64(buf[i+1])) / 2
			}
			if math.IsNaN(sample) || math.IsInf(sample, 0) {
				sample = 0
			}
			cur := float32(sample)
			if prevValid {
				for next <= float64(index) {
					t := next - float64(index-1)
					if err := writeSample(float64(prev) + (float64(cur)-float64(prev))*t); err != nil {
						return 0, err
					}
					next += ratio
				}
			}
			prev, prevValid = cur, true
			index++
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, readErr
		}
		if n == 0 {
			return 0, io.ErrNoProgress
		}
	}
	// 末帧之后没有新采样点可插值：用最后一个值补齐到源时长。
	for prevValid && next < float64(index) {
		if err := writeSample(float64(prev)); err != nil {
			return 0, err
		}
		next += ratio
	}
	if outFrames == 0 {
		return 0, errors.New("这个视频没有可处理的音轨")
	}
	header := wavHeader(targetRate, dataBytes)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	if err := writeAll(f, header); err != nil {
		return 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, err
	}
	success = true
	return float64(outFrames) / float64(targetRate), nil
}
