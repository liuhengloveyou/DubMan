package media

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/audio"
)

// TakeClip 是一句已生成的配音：音频文件和它 In 视频里的开始时间。
type TakeClip struct {
	Path  string
	Start float64
}

// MixTakes 把每句配音按各自的开始时间摆到一条与视频等长的新音轨上，
// 输出 16-bit 单声道 WAV。
//
// 刻意保持简单健壮：每句去两头静音后，从它台词的开始时间起**完整**放进音轨，
// 不截断、不变速——句子永远说得完。个别比句间空隙长的句子，尾巴自然延到
// 下一句的开头（按采样相加），这比把一句话拦腰切断听感好得多。
// duration <= 0 时按最晚一句的结束时间算总长。
func (s *Service) MixTakes(clips []TakeClip, duration float64, out string) error {
	if len(clips) == 0 {
		return errors.New("没有可用的配音片段")
	}
	total := duration
	if total <= 0 {
		for _, c := range clips {
			if end := c.Start + s.wavSeconds(c.Path); end > total {
				total = end
			}
		}
	}
	if total <= 0 {
		return errors.New("无法确定音轨长度")
	}

	// 统一重采样到第一段的采样率；引擎输出的采样率一致，正常不会触发。
	targetRate, err := s.wavRate(clips[0].Path)
	if err != nil {
		return err
	}
	if targetRate < 8000 {
		targetRate = 24000
	}
	frames := int64(math.Ceil(total * float64(targetRate)))
	buf := make([]float32, frames)

	for _, c := range clips {
		samples, rate, err := s.decodeMono(c.Path)
		if err != nil {
			return fmt.Errorf("解码 %s 失败: %w", filepath.Base(c.Path), err)
		}
		// 去句首/句尾静音：TTS 输出常带起音与收尾静音，不去掉配音
		// 会比原说话人晚出声、句尾也拖沓。
		samples = trimSilence(samples, rate, 1*time.Second)
		// 防削波：单句峰值超过 0.95 时整句等比压回。
		gain := 1.0
		if peak := peakOf(samples); peak > 0.95 {
			gain = 0.95 / peak
		}
		// 统一重采样到目标采样率（线性插值；ratio=1 时就是原样拷贝）。
		mono := resampleLinear(samples, float64(rate)/float64(targetRate))
		start := int64(math.Floor(c.Start * float64(targetRate)))
		if start < 0 {
			start = 0
		}
		written := int64(len(mono))
		if start+written > frames {
			written = frames - start // 音轨本身到头了才截
		}
		if written <= 0 {
			continue
		}
		// 接缝做短淡入淡出，避免波形突变出咔哒声。
		fadeIn := int64(0.008 * float64(targetRate))
		fadeOut := int64(0.012 * float64(targetRate))
		for j := int64(0); j < written; j++ {
			idx := start + j
			buf[idx] = clampSample(buf[idx] + mono[j]*float32(fadeGain(j, written, fadeIn, fadeOut)*gain))
		}
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return err
	}
	tmp := out + ".partial"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	// 带缓冲写：逐样本直写会产生千万级的小 syscall。
	w := bufio.NewWriterSize(f, 1<<18)
	if _, err := w.Write(make([]byte, 44)); err != nil {
		return err
	}
	pcm := make([]byte, 2)
	var dataBytes uint64
	for _, v := range buf {
		binary.LittleEndian.PutUint16(pcm, uint16(pcm16(float64(v))))
		if _, err := w.Write(pcm); err != nil {
			return err
		}
		dataBytes += 2
	}
	if err := w.Flush(); err != nil {
		return err
	}
	header := wavHeader(targetRate, dataBytes)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := writeAll(f, header); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		return err
	}
	success = true
	return nil
}

// decodeMono 把 WAV 解码成单声道 float32 和它的采样率。
func (s *Service) decodeMono(path string) ([]float32, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return nil, 0, err
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels < 1 || rate < 1 {
		return nil, 0, errors.New("无效的采样率或声道")
	}
	var out []float32
	buf := make([]float32, 8192/channels*channels)
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return nil, 0, errors.New("解码器返回不完整帧")
		}
		for i := 0; i < n; i += channels {
			sample := float64(buf[i])
			if channels > 1 {
				sample = (sample + float64(buf[i+1])) / 2
			}
			if math.IsNaN(sample) || math.IsInf(sample, 0) {
				sample = 0
			}
			out = append(out, float32(sample))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, 0, readErr
		}
		if n == 0 {
			return nil, 0, io.ErrNoProgress
		}
	}
	return out, rate, nil
}

func (s *Service) wavRate(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return 0, err
	}
	return d.SampleRate(), nil
}

func (s *Service) wavSeconds(path string) float64 {
	samples, rate, err := s.decodeMono(path)
	if err != nil || rate <= 0 {
		return 0
	}
	return float64(len(samples)) / float64(rate)
}

func clampSample(v float32) float32 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}

// peakOf 返回波形的峰值幅度，用于防削波。
func peakOf(samples []float32) float64 {
	peak := 0.0
	for _, v := range samples {
		if a := math.Abs(float64(v)); a > peak {
			peak = a
		}
	}
	return peak
}

// resampleLinear 用线性插值把波形从源采样率换到目标采样率（ratio = 源/目标）。
func resampleLinear(samples []float32, ratio float64) []float32 {
	if ratio <= 0 {
		return samples
	}
	if math.Abs(ratio-1) < 1e-9 {
		return samples
	}
	n := int64(math.Ceil(float64(len(samples)) / ratio))
	out := make([]float32, n)
	for j := int64(0); j < n; j++ {
		src := float64(j) * ratio
		i0 := int(src)
		if i0 >= len(samples) {
			break
		}
		frac := src - float64(i0)
		v := samples[i0]
		if i0+1 < len(samples) {
			v += (samples[i0+1] - samples[i0]) * float32(frac)
		}
		out[j] = v
	}
	return out
}

// trimSilence 去掉句首和句尾低于阈值的静音（各最多 capSeconds 秒），
// 保留 keep 毫秒的余量让起音和收音自然。TTS 输出常带两头静音，
// 不去掉的话配音对不齐画面、还白占槽位。
func trimSilence(samples []float32, rate int, capSeconds time.Duration) []float32 {
	const threshold = 0.0056 // ≈ -45 dBFS
	keep := int64(rate) * 30 / 1000
	maxCut := int64(capSeconds.Seconds() * float64(rate))
	// 句首。
	lead := int64(0)
	for lead < int64(len(samples)) && math.Abs(float64(samples[lead])) < threshold {
		lead++
	}
	// 句尾。
	trail := int64(0)
	for trail < int64(len(samples)) && math.Abs(float64(samples[int64(len(samples))-1-trail])) < threshold {
		trail++
	}
	// 各留 keep 毫秒余量，且最多裁 capSeconds。
	lead, trail = lead-keep, trail-keep
	if lead <= 0 && trail <= 0 {
		return samples
	}
	if lead > maxCut {
		lead = maxCut
	}
	if trail > maxCut {
		trail = maxCut
	}
	if lead < 0 {
		lead = 0
	}
	if trail < 0 {
		trail = 0
	}
	start, end := lead, int64(len(samples))-trail
	if end <= start {
		return samples
	}
	return samples[start:end]
}

// fadeGain 是接缝处的淡入淡出系数：take 开头 fadeIn 帧淡入、
// 结尾 fadeOut 帧淡出，避免波形突变出咔哒声。
func fadeGain(pos, total, fadeIn, fadeOut int64) float64 {
	g := 1.0
	if fadeIn > 0 && pos < fadeIn {
		g *= float64(pos+1) / float64(fadeIn)
	}
	if fadeOut > 0 && total-pos < fadeOut {
		g *= float64(total-pos) / float64(fadeOut)
	}
	return g
}
