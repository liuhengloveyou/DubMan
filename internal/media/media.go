package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/model"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
)

type Peak = model.Peak

type Quality struct {
	Duration     time.Duration
	SampleRate   int
	Channels     int
	Peak         float64
	RMS          float64
	ClippedRatio float64
	SilenceRatio float64
	Warnings     []string
	Peaks        []Peak
}

type Service struct{}

func New() *Service { return &Service{} }

func (s *Service) Convert(ctxPath, outputPath string) (Quality, error) {
	return s.convert(ctxPath, outputPath, 0)
}

// ConvertSegment converts at most the first maxSeconds of the source. Engine
// reference audio only needs a short clip, so decoding a long upload in full
// is wasted work. A maxSeconds <= 0 means the whole file.
func (s *Service) ConvertSegment(ctxPath, outputPath string, maxSeconds float64) (Quality, error) {
	return s.convert(ctxPath, outputPath, maxSeconds)
}

func (s *Service) convert(ctxPath, outputPath string, maxSeconds float64) (Quality, error) {
	in, err := os.Open(ctxPath)
	if err != nil {
		return Quality{}, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return Quality{}, fmt.Errorf("无法解码音频样本: %w", err)
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels < 1 || rate < 1 {
		return Quality{}, errors.New("音频格式无有效采样率或声道")
	}
	buf := make([]float32, 8192/channels*channels)
	pcm := make([]byte, len(buf)/channels*2)
	var peak, sumSquares float64
	var clipped, silent, frames int64
	var peaks []Peak
	framesPerPeak := max(rate/100, 1)
	current := Peak{Min: 1, Max: -1}
	peakFrames := 0
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return Quality{}, err
	}
	tmp := outputPath + ".partial"
	out, err := os.Create(tmp)
	if err != nil {
		return Quality{}, err
	}
	keepPartial := false
	defer func() {
		if !keepPartial {
			_ = out.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := writeAll(out, make([]byte, 44)); err != nil {
		return Quality{}, err
	}
	var dataBytes uint64
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return Quality{}, errors.New("音频解码器返回不完整帧")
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
			abs := math.Abs(sample)
			if abs > peak {
				peak = abs
			}
			sumSquares += sample * sample
			if abs >= 0.999 {
				clipped++
			}
			if abs < 0.002 {
				silent++
			}
			current.Min = min(current.Min, float32(sample))
			current.Max = max(current.Max, float32(sample))
			peakFrames++
			frames++
			if peakFrames == framesPerPeak {
				peaks = append(peaks, current)
				current, peakFrames = Peak{Min: 1, Max: -1}, 0
			}
		}
		chunkBytes := uint64(pcmSamples * 2)
		if dataBytes+chunkBytes > uint64(^uint32(0))-36 {
			return Quality{}, errors.New("样本无法写入标准 WAV：文件大小超过 4 GB")
		}
		if err := writeAll(out, pcm[:pcmSamples*2]); err != nil {
			return Quality{}, err
		}
		dataBytes += chunkBytes
		if maxSeconds > 0 && float64(frames)/float64(rate) >= maxSeconds {
			break
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return Quality{}, readErr
		}
		if n == 0 {
			return Quality{}, io.ErrNoProgress
		}
	}
	if peakFrames > 0 {
		peaks = append(peaks, current)
	}
	if frames == 0 {
		return Quality{}, errors.New("样本没有可播放的音频")
	}
	header := wavHeader(rate, dataBytes)
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return Quality{}, err
	}
	if err := writeAll(out, header); err != nil {
		return Quality{}, err
	}
	if err := out.Sync(); err != nil {
		return Quality{}, err
	}
	if err := out.Close(); err != nil {
		return Quality{}, err
	}
	if err := os.Rename(tmp, outputPath); err != nil {
		return Quality{}, err
	}
	keepPartial = true
	q := Quality{
		Duration:   time.Duration(float64(frames) / float64(rate) * float64(time.Second)),
		SampleRate: rate, Channels: channels, Peak: peak,
		RMS:          math.Sqrt(sumSquares / float64(frames)),
		ClippedRatio: float64(clipped) / float64(frames),
		SilenceRatio: float64(silent) / float64(frames), Peaks: peaks,
	}
	if q.RMS < 0.015 {
		q.Warnings = append(q.Warnings, "样本音量偏低或静音较多")
	}
	if q.ClippedRatio > 0.01 {
		q.Warnings = append(q.Warnings, "样本存在明显削波失真")
	}
	if q.SilenceRatio > 0.5 {
		q.Warnings = append(q.Warnings, "样本中静音比例较高")
	}
	return q, nil
}

func wavHeader(sampleRate int, dataBytes uint64) []byte {
	header := make([]byte, 44)
	copy(header[:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(dataBytes+36))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], 1)
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(header[32:34], 2)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(dataBytes))
	return header
}

func pcm16(sample float64) int16 {
	sample = min(max(sample, -1), 1)
	value := math.Round(sample * (1 << 15))
	value = min(value, 1<<15-1)
	return int16(value)
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		data = data[n:]
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// Peaks 解码音频文件并计算用于绘制波形的峰值，不写任何文件。
func (s *Service) Peaks(path string) ([]Peak, error) {
	return s.peaks(path, 0)
}

// PeaksSegment 只解码开头 maxSeconds 的峰值，供大文件快速预览；maxSeconds <= 0 表示整段。
func (s *Service) PeaksSegment(path string, maxSeconds float64) ([]Peak, error) {
	return s.peaks(path, maxSeconds)
}

func (s *Service) peaks(path string, maxSeconds float64) ([]Peak, error) {
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return nil, fmt.Errorf("无法解码音频样本: %w", err)
	}
	channels, rate := d.Channels(), d.SampleRate()
	if channels < 1 || rate < 1 {
		return nil, errors.New("音频格式无有效采样率或声道")
	}
	buf := make([]float32, 8192/channels*channels)
	var peaks []Peak
	framesPerPeak := max(rate/100, 1)
	current := Peak{Min: 1, Max: -1}
	peakFrames, frames := 0, int64(0)
	for {
		n, readErr := d.Read(buf)
		if n%channels != 0 {
			return nil, errors.New("音频解码器返回不完整帧")
		}
		for i := 0; i < n; i += channels {
			sample := float64(buf[i])
			if channels > 1 {
				sample = (sample + float64(buf[i+1])) / 2
			}
			if math.IsNaN(sample) || math.IsInf(sample, 0) {
				sample = 0
			}
			current.Min = min(current.Min, float32(sample))
			current.Max = max(current.Max, float32(sample))
			peakFrames++
			frames++
			if peakFrames == framesPerPeak {
				peaks = append(peaks, current)
				current, peakFrames = Peak{Min: 1, Max: -1}, 0
			}
		}
		if maxSeconds > 0 && float64(frames)/float64(rate) >= maxSeconds {
			break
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
	if peakFrames > 0 {
		peaks = append(peaks, current)
	}
	if frames == 0 {
		return nil, errors.New("样本没有可播放的音频")
	}
	return peaks, nil
}

// Duration 只读取容器的时长信息，不解码音频数据，用于选文件后立刻显示时长。
func (s *Service) Duration(path string) (time.Duration, error) {
	in, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		return 0, fmt.Errorf("无法读取时长: %w", err)
	}
	frames := d.Len()
	if frames < 0 {
		return 0, errors.New("该文件未提供时长信息")
	}
	return time.Duration(float64(frames) / float64(d.SampleRate()) * float64(time.Second)), nil
}

func (s *Service) Play(path string) (*audio.Player, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return p, nil
}

func IsSupported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".mp3", ".m4a", ".aac", ".mp4", ".mov":
		return true
	default:
		return false
	}
}

func ValidateWAV(data []byte) error {
	if len(data) < 44 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return errors.New("引擎输出不是有效 WAV 文件")
	}
	if _, _, err := audio.NewDecoder(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("无法读取生成音频: %w", err)
	}
	return nil
}

func WAVDuration(data []byte) (time.Duration, error) {
	d, _, err := audio.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	frames := d.Len()
	if frames < 0 {
		return 0, errors.New("生成音频未提供可确定的时长")
	}
	return time.Duration(float64(frames) / float64(d.SampleRate()) * float64(time.Second)), nil
}
