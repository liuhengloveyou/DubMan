package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"DubMan/internal/platform"
)

var (
	ErrEngineMissing = errors.New("本地语音引擎缺失")
	ErrModelMissing  = errors.New("语音模型尚未下载")
	ErrEngineFailed  = errors.New("语音引擎运行失败")
	ErrInvalidAudio  = errors.New("引擎返回的音频无效")
	ErrUnsupported   = platform.ErrUnsupported
)

type Device struct {
	Backend     string `json:"backend"`
	Registry    string `json:"registry"`
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Memory      struct {
		FreeBytes  int64 `json:"free_bytes"`
		TotalBytes int64 `json:"total_bytes"`
	} `json:"memory"`
}

type deviceList struct {
	Devices []Device `json:"devices"`
}

type Synthesis struct {
	Text          string
	ReferencePath string
	ReferenceText string
	Language      string
	ModelFamily   string
	ModelID       string
}

// Conversion 是一段音频的声音转换请求：audio 与参考样本都是
// 服务器进程同机可读的 WAV 路径，不存在上传体积限制。
type Conversion struct {
	AudioPath     string
	ReferencePath string
	ModelFamily   string
}

// Transcription 是一段待识别的音频请求。音频是服务器进程同机可读的 WAV 路径。
type Transcription struct {
	AudioPath string
}

// Transcript 是自动识别结果：segments 是带时间的句子，
// turns 是带说话人的时间段；MOSS 一类模型两者都会给出。
type Transcript struct {
	Text     string
	Language string
	Segments []TranscriptSegment
	Turns    []TranscriptTurn
}

type TranscriptSegment struct {
	Start float64
	End   float64
	Text  string
	// Confidence 是模型给出的句级置信度（0–1）；模型不支持时为 0。
	Confidence float64
}

type TranscriptTurn struct {
	Start      float64
	End        float64
	SpeakerID  string
	Text       string
	Confidence float64
}

type Service interface {
	Probe(context.Context) ([]Device, string, error)
	SetModel(path, family, id string)
	SetConversionModel(path, family, id string)
	SetTranscribeModel(path, family string)
	Start(context.Context) error
	Synthesize(context.Context, Synthesis) ([]byte, error)
	Convert(context.Context, Conversion) ([]byte, error)
	Transcribe(context.Context, Transcription) (Transcript, error)
	Close()
}

type Manager struct {
	startMu  sync.Mutex
	probeMu  sync.Mutex
	mu       sync.Mutex
	dir      string
	userData string
	cmd      *exec.Cmd
	baseURL  string
	client   *http.Client

	ttsPath   string
	ttsFamily string
	ttsID     string
	vcPath    string
	vcFamily  string
	asrPath   string
	asrFamily string
	lastCfg   string

	device   Device
	cmdDone  chan struct{}
	probed   bool
	devices  []Device
	backend  string
	probeErr error
}

func New(userData, engineDir string) *Manager {
	return &Manager{userData: userData, dir: engineDir, client: &http.Client{Timeout: 10 * time.Minute}}
}

func (m *Manager) EnginePath() string {
	if m.dir == "" {
		return ""
	}
	return filepath.Join(m.dir, platform.ServerName())
}

func (m *Manager) SetModel(path, family, id string) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	m.ttsPath, m.ttsFamily, m.ttsID = path, family, id
	m.mu.Unlock()
}

// SetConversionModel 注册声音转换（vc）模型；与 TTS 模型可以同时注册，
// 服务器按需加载并在显存吃紧时换入换出。
func (m *Manager) SetConversionModel(path, family, id string) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	m.vcPath, m.vcFamily = path, family
	m.mu.Unlock()
}

// SetTranscribeModel 注册自动识别（asr）模型，用于从视频音轨转写台词与说话人。
func (m *Manager) SetTranscribeModel(path, family string) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	m.asrPath, m.asrFamily = path, family
	m.mu.Unlock()
}

// Entry 描述 config 里一个模型注册项。
type Entry struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Path   string `json:"path"`
	Task   string `json:"task"`
	Mode   string `json:"mode"`
}

type serverConfig struct {
	LazyLoad        bool    `json:"lazy_load"`
	MaxLoadedModels int     `json:"max_loaded_models"`
	Threads         int     `json:"threads"`
	Models          []Entry `json:"models"`
}

const (
	ttsEntryID = "dubman-tts"
	vcEntryID  = "dubman-vc"
	asrEntryID = "dubman-asr"
)

// buildConfig 依据当前注册且文件确实存在的模型生成服务器配置。
// 三个任务都没准备好时返回 nil。
func (m *Manager) buildConfig() *serverConfig {
	var entries []Entry
	if m.ttsPath != "" && fileExists(m.ttsPath) {
		entries = append(entries, Entry{
			ID: ttsEntryID, Family: m.ttsFamily, Path: m.ttsPath,
			Task: "clon", Mode: "offline",
		})
	}
	if m.vcPath != "" && fileExists(m.vcPath) {
		entries = append(entries, Entry{
			ID: vcEntryID, Family: m.vcFamily, Path: m.vcPath,
			Task: "vc", Mode: "offline",
		})
	}
	if m.asrPath != "" && fileExists(m.asrPath) {
		entries = append(entries, Entry{
			ID: asrEntryID, Family: m.asrFamily, Path: m.asrPath,
			Task: "asr", Mode: "offline",
		})
	}
	if len(entries) == 0 {
		return nil
	}
	// lazy_load + 单常驻模型：请求时才加载，加载新模型先淘汰旧模型，
	// 避免两个大模型同时占满显存。
	return &serverConfig{
		LazyLoad: true, MaxLoadedModels: 1, Threads: 4,
		Models: entries,
	}
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (m *Manager) Probe(ctx context.Context) ([]Device, string, error) {
	m.probeMu.Lock()
	defer m.probeMu.Unlock()
	if m.probed {
		return append([]Device(nil), m.devices...), m.backend, m.probeErr
	}
	devices, backend, err := m.detectDevices(ctx)
	m.devices = append([]Device(nil), devices...)
	m.backend, m.probeErr, m.probed = backend, err, true
	return append([]Device(nil), m.devices...), m.backend, m.probeErr
}

func (m *Manager) detectDevices(ctx context.Context) ([]Device, string, error) {
	if !platform.Supported() {
		return nil, "", ErrUnsupported
	}
	path := m.EnginePath()
	if path == "" {
		return nil, "", ErrEngineMissing
	}
	if _, err := os.Stat(path); err != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrEngineMissing, path)
	}
	cmd := exec.CommandContext(ctx, path, "--list-devices", "--json")
	platform.ConfigureProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("%w: device probe: %v", ErrEngineFailed, err)
	}
	devices, err := parseDevices(out)
	if err != nil {
		return nil, "", fmt.Errorf("%w: invalid device list: %v", ErrEngineFailed, err)
	}
	return devices, chooseDevice(devices), nil
}

func parseDevices(data []byte) ([]Device, error) {
	var response deviceList
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, err
	}
	return response.Devices, nil
}

func chooseDevice(devices []Device) string {
	rank := map[string]int{}
	for i, backend := range platform.DefaultBackends() {
		rank[backend] = len(platform.DefaultBackends()) - i
	}
	candidates := make([]Device, 0)
	for _, d := range devices {
		if d.Backend != "" && d.Type != "cpu" && rank[d.Backend] > 0 {
			candidates = append(candidates, d)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if rank[candidates[i].Backend] != rank[candidates[j].Backend] {
			return rank[candidates[i].Backend] > rank[candidates[j].Backend]
		}
		return candidates[i].Memory.FreeBytes > candidates[j].Memory.FreeBytes
	})
	if len(candidates) > 0 {
		return candidates[0].Backend
	}
	return "cpu"
}

func (m *Manager) Start(ctx context.Context) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	cfg := m.buildConfig()
	if cfg == nil {
		m.mu.Unlock()
		return ErrModelMissing
	}
	m.mu.Unlock()
	if !platform.Supported() {
		return ErrUnsupported
	}
	devices, backend, err := m.Probe(ctx)
	if err != nil {
		if errors.Is(err, ErrEngineMissing) || errors.Is(err, ErrUnsupported) {
			return err
		}
		backend = "cpu"
		devices = nil
	}
	var selected Device
	for _, d := range devices {
		if d.Backend == backend {
			selected = d
			break
		}
	}
	m.mu.Lock()
	m.device = selected
	m.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(m.userData, "logs"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(m.userData, "voices"), 0o700); err != nil {
		return err
	}
	cfgPath := filepath.Join(m.userData, "engine.json")
	if err := writeServerConfig(cfgPath, cfg); err != nil {
		return err
	}
	signature := fmt.Sprintf("%s|%s|%s", backend, selected.Name, cfgSignature(cfg))
	for attempt := 0; attempt < 5; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		m.mu.Lock()
		if m.cmd != nil && m.cmd.Process != nil {
			if m.lastCfg == signature {
				// 已在运行且配置没变，直接复用。
				m.mu.Unlock()
				return nil
			}
			// 注册的模型变了：换配置需要重启子进程。
			old, done := m.cmd, m.cmdDone
			m.cmd, m.baseURL, m.cmdDone, m.lastCfg = nil, "", nil, ""
			m.mu.Unlock()
			m.stopProcess(old, done)
		} else {
			m.mu.Unlock()
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		args := []string{
			"--no-ui", "--config", cfgPath,
			"--backend", backend, "--host", "127.0.0.1", "--port", fmt.Sprint(port),
			"--voice-dir", filepath.Join(m.userData, "voices"),
		}
		if selected.Name != "" {
			args = append(args, "--device-name", selected.Name)
		}
		cmd := exec.Command(m.EnginePath(), args...)
		platform.ConfigureProcess(cmd)
		logFile, logErr := os.OpenFile(filepath.Join(m.userData, "logs", "audiocpp.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if logErr == nil {
			cmd.Stdout, cmd.Stderr = logFile, logFile
		}
		if err := cmd.Start(); err != nil {
			if logFile != nil {
				_ = logFile.Close()
			}
			continue
		}
		m.mu.Lock()
		if m.cmd != nil && m.cmd.Process != nil {
			m.mu.Unlock()
			_ = cmd.Process.Kill()
			return nil
		}
		m.cmd = cmd
		m.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		done := make(chan struct{})
		m.cmdDone = done
		m.mu.Unlock()
		go func() {
			_ = cmd.Wait()
			if logFile != nil {
				_ = logFile.Close()
			}
			close(done)
			m.mu.Lock()
			if m.cmd == cmd {
				m.cmd, m.baseURL, m.cmdDone, m.lastCfg = nil, "", nil, ""
			}
			m.mu.Unlock()
		}()
		if err := m.waitReady(ctx); err == nil {
			m.mu.Lock()
			m.lastCfg = signature
			m.mu.Unlock()
			return nil
		} else {
			m.stopProcess(cmd, done)
			m.mu.Lock()
			if m.cmd == cmd {
				m.cmd, m.baseURL, m.cmdDone = nil, "", nil
			}
			m.mu.Unlock()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if attempt == 4 {
				return fmt.Errorf("%w: server did not become ready: %v", ErrEngineFailed, err)
			}
		}
	}
	return fmt.Errorf("%w: unable to start server", ErrEngineFailed)
}

func writeServerConfig(path string, cfg *serverConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func cfgSignature(cfg *serverConfig) string {
	data, err := json.Marshal(cfg)
	if err != nil {
		return "unmarshalable"
	}
	return string(data)
}

func (m *Manager) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		m.mu.Lock()
		url := m.baseURL + "/health"
		m.mu.Unlock()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		resp, err := m.client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return errors.New("等待语音引擎就绪超时")
}

// speechOptions 返回各模型家族克隆合成时必须显式给出的选项。
func speechOptions(family string) map[string]any {
	switch family {
	case "cosyvoice3":
		return map[string]any{"template_name": "zero_shot"}
	case "qwen3_tts":
		// 不依赖参考文本也能克隆。
		return map[string]any{"x_vector_only_mode": true}
	default:
		return map[string]any{}
	}
}

// speechLanguage 把界面的语言取值转成各家族认识的语言标签。
// 返回空字符串表示该家族自行判断语言，请求里不带 language 字段。
func speechLanguage(family, language string) string {
	switch family {
	case "fish_audio", "voxcpm2":
		return ""
	case "index_tts2":
		switch language {
		case "zh", "en", "ja", "es", "ar":
			return language
		default:
			return "auto"
		}
	case "fireredtts3":
		switch language {
		case "yue":
			return "Cantonese"
		case "en":
			return "English"
		case "ja":
			return "Japanese"
		case "ko":
			return "Korean"
		case "de":
			return "German"
		case "es":
			return "Spanish"
		case "fr":
			return "French"
		case "it":
			return "Italian"
		case "ru":
			return "Russian"
		default:
			return "Chinese"
		}
	default:
		return language
	}
}

func (m *Manager) Synthesize(ctx context.Context, req Synthesis) ([]byte, error) {
	if err := m.Start(ctx); err != nil {
		return nil, err
	}
	body := map[string]any{
		"model": ttsEntryID, "input": req.Text, "voice_ref": req.ReferencePath,
		"response_format": "wav", "options": speechOptions(req.ModelFamily),
	}
	if language := speechLanguage(req.ModelFamily, req.Language); language != "" {
		body["language"] = language
	}
	if strings.TrimSpace(req.ReferenceText) != "" {
		body["reference_text"] = req.ReferenceText
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	url := m.baseURL + "/v1/audio/speech"
	m.mu.Unlock()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEngineFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return nil, fmt.Errorf("%w: HTTP %s: %s", ErrEngineFailed, resp.Status, strings.TrimSpace(string(msg)))
	}
	audio, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if len(audio) < 12 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return nil, ErrInvalidAudio
	}
	return audio, nil
}

// taskResult 对应 POST /v1/tasks/run 的响应：audio 是 Base64 编码的 PCM16 WAV。
type taskResult struct {
	Audio      string `json:"audio"`
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
}

// Convert 把一段换声请求交给引擎的 vc 任务，返回换声后的 WAV。
func (m *Manager) Convert(ctx context.Context, req Conversion) ([]byte, error) {
	if err := m.Start(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	vcRegistered := m.vcPath != "" && fileExists(m.vcPath)
	url := m.baseURL + "/v1/tasks/run"
	m.mu.Unlock()
	if !vcRegistered {
		return nil, fmt.Errorf("%w：改音色模型尚未就绪", ErrModelMissing)
	}
	body := map[string]any{
		"model": vcEntryID,
		"request": map[string]any{
			"audio":     req.AudioPath,
			"voice_ref": req.ReferencePath,
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEngineFailed, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w: HTTP %s: %s", ErrEngineFailed, resp.Status, strings.TrimSpace(string(data)))
	}
	var result taskResult
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("%w: 转换结果无法解析: %v", ErrEngineFailed, err)
	}
	audio, err := decodeBase64WAV(result.Audio)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidAudio, err)
	}
	if len(audio) < 12 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return nil, ErrInvalidAudio
	}
	return audio, nil
}

func (m *Manager) Transcribe(ctx context.Context, req Transcription) (Transcript, error) {
	if err := m.Start(ctx); err != nil {
		return Transcript{}, err
	}
	m.mu.Lock()
	asrReady := m.asrPath != "" && fileExists(m.asrPath)
	url := m.baseURL + "/v1/audio/transcriptions/details"
	m.mu.Unlock()
	if !asrReady {
		return Transcript{}, ErrModelMissing
	}
	body := map[string]any{"model": asrEntryID, "audio": req.AudioPath}
	payload, err := json.Marshal(body)
	if err != nil {
		return Transcript{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Transcript{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(httpReq)
	if err != nil {
		return Transcript{}, fmt.Errorf("%w: %v", ErrEngineFailed, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Transcript{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Transcript{}, fmt.Errorf("%w: HTTP %s: %s", ErrEngineFailed, resp.Status, strings.TrimSpace(string(data)))
	}
	result, err := parseTranscriptDetails(data)
	if err != nil {
		return Transcript{}, fmt.Errorf("%w: 识别结果无法解析: %v", ErrEngineFailed, err)
	}
	return result, nil
}

type transcriptDetails struct {
	Text       string `json:"text"`
	Language   string `json:"language"`
	SampleRate int    `json:"sample_rate"`
	Segments   []struct {
		StartSample int64   `json:"start_sample"`
		EndSample   int64   `json:"end_sample"`
		Confidence  float64 `json:"confidence"`
		Text        string  `json:"text"`
	} `json:"segments"`
	SpeakerTurns []struct {
		StartSample int64   `json:"start_sample"`
		EndSample   int64   `json:"end_sample"`
		SpeakerID   string  `json:"speaker_id"`
		Confidence  float64 `json:"confidence"`
		Text        string  `json:"text"`
	} `json:"speaker_turns"`
}

// parseTranscriptDetails 把 /v1/audio/transcriptions/details 的采样点偏移
// 换算成秒。服务端只有给出数组时才返回 sample_rate，所以数组存在而采样率
// 缺失时按 16 kHz 处理。
func parseTranscriptDetails(data []byte) (Transcript, error) {
	var raw transcriptDetails
	if err := json.Unmarshal(data, &raw); err != nil {
		return Transcript{}, err
	}
	rate := float64(raw.SampleRate)
	if rate <= 0 {
		rate = 16000
	}
	toSeconds := func(sample int64) float64 {
		if sample <= 0 {
			return 0
		}
		return float64(sample) / rate
	}
	out := Transcript{Text: strings.TrimSpace(raw.Text), Language: raw.Language}
	for _, seg := range raw.Segments {
		out.Segments = append(out.Segments, TranscriptSegment{
			Start:      toSeconds(seg.StartSample),
			End:        toSeconds(seg.EndSample),
			Text:       strings.TrimSpace(seg.Text),
			Confidence: seg.Confidence,
		})
	}
	for _, turn := range raw.SpeakerTurns {
		out.Turns = append(out.Turns, TranscriptTurn{
			Start:      toSeconds(turn.StartSample),
			End:        toSeconds(turn.EndSample),
			SpeakerID:  strings.TrimSpace(turn.SpeakerID),
			Text:       strings.TrimSpace(turn.Text),
			Confidence: turn.Confidence,
		})
	}
	return out, nil
}

func decodeBase64WAV(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("转换结果没有音频数据")
	}
	if prefix, rest, ok := strings.Cut(value, ","); ok && strings.HasPrefix(prefix, "data:") {
		value = rest
	}
	return base64.StdEncoding.DecodeString(value)
}

func (m *Manager) Device() Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.device
}

func (m *Manager) Close() {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	if m.cmd == nil || m.cmd.Process == nil {
		return
	}
	cmd := m.cmd
	done := m.cmdDone
	m.cmd, m.baseURL = nil, ""
	m.cmdDone = nil
	m.stopProcess(cmd, done)
}

func (m *Manager) stopProcess(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	proc := cmd.Process
	if runtime.GOOS == "windows" {
		_ = proc.Kill()
	} else {
		_ = proc.Signal(os.Interrupt)
		if done != nil {
			select {
			case <-done:
				return
			case <-time.After(2 * time.Second):
			}
		}
		_ = proc.Kill()
	}
}

func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cmd != nil && m.cmd.Process != nil
}
