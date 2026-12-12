//go:build !cgo

package voicerec

// MyGo 的 dev/build 默认以 CGO_ENABLED=0 构建（cmd/mygo/proc.go），
// malgo 是纯 cgo 绑定，无法用于这些构建。这里用随包内置的 ffmpeg 采集
// 麦克风并输出裸 PCM，由本包写成 WAV：纯 Go、无 cgo，且与项目其余
// FFmpeg 能力（avfoundation / dshow / pulse）保持一致。

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"DubMan/internal/platform"
)

const (
	captureSampleRate = uint32(48000)
	captureChannels   = uint32(1)
	captureQueueSize  = 64
	startupTimeout    = 5 * time.Second
	shutdownTimeout   = 3 * time.Second
)

type recorder struct {
	mu      sync.Mutex
	ffmpeg  string
	session *recordingSession
}

type recordingSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *syncBuffer
	file   *os.File
	path   string

	chunks chan []byte
	done   chan writerResult
	reads  chan error
	first  chan struct{}
	exited chan struct{}

	exitMu  sync.Mutex
	exitErr error
	level   atomic.Uint64
	rate    uint32
	chans   uint32
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// NewRecorder 在无 cgo 构建里用内置 ffmpeg 采集；找不到 ffmpeg 时如实报错，
// UI 会显示「麦克风不可用」而不是给一个永远失败的录音按钮。
func NewRecorder() (Recorder, error) {
	bin, err := resolveFFmpeg()
	if err != nil {
		return nil, err
	}
	return &recorder{ffmpeg: bin}, nil
}

func resolveFFmpeg() (string, error) {
	if dir := platform.ResolveFFmpegDir(); dir != "" {
		return filepath.Join(dir, platform.FFmpegName()), nil
	}
	if p, err := exec.LookPath(platform.FFmpegName()); err == nil {
		return p, nil
	}
	return "", errors.New("未找到内置 ffmpeg，麦克风录音不可用")
}

type captureInput struct {
	name string
	args []string
}

// captureInputs 按平台给出候选采集设备。启动失败时依次尝试下一个，
// 并把真实错误作为最后一次失败原因返回。
func captureInputs(bin string) []captureInput {
	device := os.Getenv("DubMan_AUDIO_DEVICE")
	switch runtime.GOOS {
	case "darwin":
		if device == "" {
			device = ":0"
		}
		return []captureInput{{name: device, args: []string{"-f", "avfoundation", "-i", device}}}
	case "windows":
		if device == "" {
			device = firstDShowAudio(bin)
		}
		if device == "" {
			return nil
		}
		return []captureInput{{name: device, args: []string{"-f", "dshow", "-i", "audio=" + device}}}
	case "linux":
		if device == "" {
			device = "default"
		}
		return []captureInput{
			{name: "pulse:" + device, args: []string{"-f", "pulse", "-i", device}},
			{name: "alsa:" + device, args: []string{"-f", "alsa", "-i", device}},
		}
	}
	return nil
}

// firstDShowAudio 列出 Windows 的第一个音频输入设备名。
func firstDShowAudio(bin string) string {
	out, _ := exec.Command(bin, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy").CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, "(audio)") {
			continue
		}
		first, rest, ok := strings.Cut(line, `"`)
		if !ok {
			continue
		}
		_ = first
		name, _, ok := strings.Cut(rest, `"`)
		if ok && name != "" {
			return name
		}
	}
	return ""
}

func (r *recorder) Start(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != nil {
		return errors.New("录音已经在进行中")
	}
	inputs := captureInputs(r.ffmpeg)
	if len(inputs) == 0 {
		return fmt.Errorf("当前平台暂不支持麦克风录音")
	}
	var lastErr error
	for _, input := range inputs {
		s, err := r.startCapture(path, input)
		if err == nil {
			r.session = s
			return nil
		}
		lastErr = err
	}
	return lastErr
}

func (r *recorder) startCapture(path string, input captureInput) (*recordingSession, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("创建录音文件失败：%w", err)
	}
	fail := func(err error) (*recordingSession, error) {
		_ = file.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if _, err := file.Write(make([]byte, 44)); err != nil {
		return fail(fmt.Errorf("初始化 WAV 文件失败：%w", err))
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats"}
	args = append(args, input.args...)
	// 统一为 48kHz / 单声道 / s16le，写进 WAV 头；-vn 防止误采视频流。
	args = append(args, "-vn", "-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd := exec.Command(r.ffmpeg, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(fmt.Errorf("建立采集控制通道失败：%w", err))
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fail(fmt.Errorf("建立音频数据通道失败：%w", err))
	}
	stderr := &syncBuffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return fail(fmt.Errorf("启动音频采集失败：%w", err))
	}
	s := &recordingSession{
		cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, file: file, path: path,
		chunks: make(chan []byte, captureQueueSize), done: make(chan writerResult, 1),
		reads: make(chan error, 1), first: make(chan struct{}), exited: make(chan struct{}),
		rate: captureSampleRate, chans: captureChannels,
	}
	go func() {
		err := cmd.Wait()
		s.exitMu.Lock()
		s.exitErr = err
		s.exitMu.Unlock()
		close(s.exited)
	}()
	go s.readLoop()
	go s.writeLoop()

	select {
	case <-s.first:
		return s, nil
	case <-s.exited:
		_ = s.shutdown()
		_ = os.Remove(path)
		return nil, fmt.Errorf("启动麦克风失败（%s）：%s", input.name, s.detail())
	case <-time.After(startupTimeout):
		_ = s.shutdown()
		_ = os.Remove(path)
		return nil, fmt.Errorf("麦克风没有返回音频数据（%s），请检查系统麦克风权限", input.name)
	}
}

func (s *recordingSession) readLoop() {
	buf := make([]byte, 32*1024)
	first := false
	var readErr error
	for {
		n, err := s.stdout.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			updatePeak(&s.level, chunk)
			s.chunks <- chunk // 管道背压：写盘慢时自然减速，不丢样本
			if !first {
				first = true
				close(s.first)
			}
		}
		if err != nil {
			if err != io.EOF {
				readErr = err
			}
			break
		}
	}
	s.reads <- readErr
	close(s.chunks)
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

func (s *recordingSession) detail() string {
	msg := strings.TrimSpace(s.stderr.String())
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	if msg == "" {
		msg = "采集进程提前退出"
	}
	s.exitMu.Lock()
	err := s.exitErr
	s.exitMu.Unlock()
	if err != nil {
		return msg + "（" + err.Error() + "）"
	}
	return msg
}

func (s *recordingSession) shutdown() error {
	_, _ = io.WriteString(s.stdin, "q\n")
	_ = s.stdin.Close()
	if !waitClosed(s.exited, shutdownTimeout) {
		_ = s.cmd.Process.Kill()
		_ = waitClosed(s.exited, 2*time.Second)
	}
	var readErr error
	select {
	case readErr = <-s.reads:
	case <-time.After(2 * time.Second):
		_ = s.stdout.Close()
		readErr = <-s.reads
	}
	result := <-s.done
	headerErr := writeWAVHeader(s.file, s.rate, s.chans, result.dataBytes)
	closeErr := s.file.Close()

	s.exitMu.Lock()
	exitErr := s.exitErr
	s.exitMu.Unlock()
	var errs []string
	if exitErr != nil {
		errs = append(errs, "采集进程异常退出："+s.detail())
	}
	if readErr != nil {
		errs = append(errs, "读取音频数据失败："+readErr.Error())
	}
	if result.err != nil {
		errs = append(errs, "写入录音文件失败："+result.err.Error())
	}
	if result.dataBytes == 0 {
		errs = append(errs, "没有采集到音频数据，请检查麦克风权限")
	}
	if headerErr != nil {
		errs = append(errs, "完成 WAV 文件失败："+headerErr.Error())
	}
	if closeErr != nil {
		errs = append(errs, "关闭录音文件失败："+closeErr.Error())
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "；"))
	}
	return nil
}

func waitClosed(ch <-chan struct{}, d time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

func (r *recorder) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.session
	if s == nil {
		return errors.New("没有正在进行的录音")
	}
	r.session = nil
	err := s.shutdown()
	s.level.Store(math.Float64bits(0))
	return err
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
