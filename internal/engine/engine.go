package engine

import (
	"bytes"
	"context"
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

type Service interface {
	Probe(context.Context) ([]Device, string, error)
	SetModel(path, family, id string)
	Start(context.Context) error
	Synthesize(context.Context, Synthesis) ([]byte, error)
	Close()
}

type Manager struct {
	startMu   sync.Mutex
	probeMu   sync.Mutex
	mu        sync.Mutex
	dir       string
	userData  string
	cmd       *exec.Cmd
	baseURL   string
	client    *http.Client
	modelPath string
	family    string
	modelID   string
	device    Device
	cmdDone   chan struct{}
	probed    bool
	devices   []Device
	backend   string
	probeErr  error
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
	m.modelPath, m.family, m.modelID = path, family, id
	m.mu.Unlock()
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
	if m.cmd != nil && m.cmd.Process != nil {
		m.mu.Unlock()
		return nil
	}
	modelPath, family, modelID := m.modelPath, m.family, m.modelID
	m.mu.Unlock()
	if !platform.Supported() {
		return ErrUnsupported
	}
	if modelPath == "" {
		return ErrModelMissing
	}
	if _, err := os.Stat(modelPath); err != nil {
		return fmt.Errorf("%w: %s", ErrModelMissing, modelPath)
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
	for attempt := 0; attempt < 5; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		args := []string{
			"--no-ui", "--model", modelPath, "--family", family, "--model-id", modelID,
			"--task", "clon", "--backend", backend, "--host", "127.0.0.1", "--port", fmt.Sprint(port),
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
				m.cmd, m.baseURL, m.cmdDone = nil, "", nil
			}
			m.mu.Unlock()
		}()
		if err := m.waitReady(ctx); err == nil {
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

func (m *Manager) Synthesize(ctx context.Context, req Synthesis) ([]byte, error) {
	if err := m.Start(ctx); err != nil {
		return nil, err
	}
	options := map[string]any{}
	switch req.ModelFamily {
	case "cosyvoice3":
		options["template_name"] = "zero_shot"
	case "qwen3_tts":
		options["x_vector_only_mode"] = true
	}
	body := map[string]any{
		"model": m.modelID, "input": req.Text, "voice_ref": req.ReferencePath,
		"language": req.Language, "response_format": "wav", "options": options,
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
