//go:build cgo

package voicerec

import (
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/malgo"
)

const (
	captureSampleRate = uint32(48000)
	captureChannels   = uint32(1)
	captureQueueSize  = 64
)

type recorder struct {
	mu      sync.Mutex
	session *recordingSession
}

type recordingSession struct {
	device  *malgo.Device
	context *malgo.AllocatedContext
	file    *os.File
	chunks  chan []byte
	done    chan writerResult
	dropped atomic.Uint64
	level   atomic.Uint64
	rate    uint32
	chans   uint32
}

// NewRecorder creates a recorder backed by miniaudio.
func NewRecorder() (Recorder, error) {
	return &recorder{}, nil
}

func (r *recorder) Start(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != nil {
		return errors.New("录音已经在进行中")
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("创建录音文件失败：%w", err)
	}
	if _, err := file.Write(make([]byte, 44)); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return fmt.Errorf("初始化 WAV 文件失败：%w", err)
	}

	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return fmt.Errorf("初始化音频上下文失败：%w", err)
	}

	s := &recordingSession{
		context: ctx,
		file:    file,
		chunks:  make(chan []byte, captureQueueSize),
		done:    make(chan writerResult, 1),
		rate:    captureSampleRate,
		chans:   captureChannels,
	}
	config := malgo.DefaultDeviceConfig(malgo.Capture)
	config.SampleRate = captureSampleRate
	config.PeriodSizeInMilliseconds = 10
	config.Capture.Format = malgo.FormatS16
	config.Capture.Channels = captureChannels

	device, err := malgo.InitDevice(ctx.Context, config, malgo.DeviceCallbacks{
		Data: func(_, input []byte, _ uint32) {
			if len(input) == 0 {
				return
			}
			// The miniaudio callback must not perform disk I/O or wait for the
			// writer goroutine. If the bounded queue fills, report data loss
			// when Stop finalizes the recording instead of blocking the device.
			chunk := append([]byte(nil), input...)
			select {
			case s.chunks <- chunk:
			default:
				s.dropped.Add(uint64(len(chunk)))
			}
			updatePeak(&s.level, input)
		},
	})
	if err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		_ = file.Close()
		_ = os.Remove(path)
		return fmt.Errorf("初始化麦克风失败：%w", err)
	}
	s.device = device
	if got := device.SampleRate(); got > 0 {
		s.rate = got
	}
	if got := device.CaptureChannels(); got > 0 {
		s.chans = got
	}

	go s.writeLoop()
	r.session = s
	if err := device.Start(); err != nil {
		r.session = nil
		device.Uninit()
		_ = ctx.Uninit()
		ctx.Free()
		close(s.chunks)
		result := <-s.done
		_ = file.Close()
		_ = os.Remove(path)
		if result.err != nil {
			return fmt.Errorf("启动麦克风失败：%w（写入录音缓存失败：%v）", err, result.err)
		}
		return fmt.Errorf("启动麦克风失败：%w", err)
	}
	return nil
}

func (r *recorder) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.session
	if s == nil {
		return errors.New("没有正在进行的录音")
	}
	r.session = nil

	stopErr := s.device.Stop()
	s.device.Uninit()
	contextErr := s.context.Uninit()
	s.context.Free()
	close(s.chunks)
	result := <-s.done

	headerErr := writeWAVHeader(s.file, s.rate, s.chans, result.dataBytes)
	closeErr := s.file.Close()
	s.level.Store(math.Float64bits(0))

	if stopErr != nil {
		return fmt.Errorf("停止麦克风失败：%w", stopErr)
	}
	if contextErr != nil {
		return fmt.Errorf("释放音频上下文失败：%w", contextErr)
	}
	if result.err != nil {
		return fmt.Errorf("写入录音文件失败：%w", result.err)
	}
	if dropped := s.dropped.Load(); dropped > 0 {
		return fmt.Errorf("录音数据处理队列溢出，丢失了 %d 字节；请重试录音", dropped)
	}
	if headerErr != nil {
		return fmt.Errorf("完成 WAV 文件失败：%w", headerErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭录音文件失败：%w", closeErr)
	}
	return nil
}

func (r *recorder) Level() float64 {
	r.mu.Lock()
	s := r.session
	r.mu.Unlock()
	if s == nil {
		return 0
	}
	return math.Float64frombits(s.level.Load())
}

func (r *recorder) Recording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.session != nil
}

func (s *recordingSession) writeLoop() {
	var total uint64
	var writeErr error
	for chunk := range s.chunks {
		if writeErr != nil {
			continue
		}
		n, err := s.file.Write(chunk)
		total += uint64(n)
		if err != nil {
			writeErr = err
		} else if n != len(chunk) {
			writeErr = errors.New("WAV 文件发生不完整写入")
		}
	}
	s.done <- writerResult{dataBytes: total, err: writeErr}
}
