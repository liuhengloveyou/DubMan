// Package preview 生成 muxed preview：把项目 Timeline 编译成一路混音，
// 再与源视频画面封装成一个可交给单个系统播放器播放的临时媒体文件。
//
// 预览与最终导出共用 timeline.Compiler / Mix Plan；本包只负责缓存、取消、
// 原子替换和临时文件生命周期，不解释任何 Clip 时间语义（方案 §12.1）。
package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"DubMan/internal/export"
	"DubMan/internal/playback/mixer"
	"DubMan/internal/model"
	"DubMan/internal/playback/timeline"
)

// Result 是一次成功构建的结果。Duration 是实际重建耗时，Budget 是
// 方案 §16 的延迟预算；UI 据此提示“重建较慢”，但不自行切换播放架构。
type Result struct {
	Path     string
	Key      string
	Duration time.Duration
	Budget   time.Duration
	Cached   bool
}

// BudgetFor 返回预览重建延迟预算（方案 §16）：
// 60 分钟以内 1.5s，120 分钟以内 5s，更长影片给 10s 参考值。
func BudgetFor(seconds float64) time.Duration {
	switch {
	case seconds <= 3600:
		return 1500 * time.Millisecond
	case seconds <= 7200:
		return 5 * time.Second
	default:
		return 10 * time.Second
	}
}

// Manager 串行化预览构建。新构建会取消并作废旧构建：旧任务即使完成，
// 结果也不会被登记为当前预览，避免过期内容冒充最新版本。
type Manager struct {
	dir   string
	mixer mixer.Mixer
	cache *timeline.Cache
	muxer export.Muxer

	mu         sync.Mutex
	generation uint64
	cancel     context.CancelFunc
	currentKey string
	current    string
	retired    []string
}

func New(dir string, m mixer.Mixer, cache *timeline.Cache, muxer export.Muxer) *Manager {
	return &Manager{dir: dir, mixer: m, cache: cache, muxer: muxer}
}

// ErrNotReady 表示项目还没有可预览的时间轴或视频文件。
var ErrNotReady = errors.New("当前项目没有可预览的配音时间轴")

// Current 返回当前已登记的预览文件路径（可能已被外部删除，调用方需 Stat）。
func (m *Manager) Current() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

// Build 生成（或复用）项目当前状态的 muxed preview。
// 传入的 project 会被深拷贝，构建期间后续编辑不会改变本次输入。
func (m *Manager) Build(ctx context.Context, p model.Project, onProgress func(float64)) (Result, error) {
	if p.VideoPath == "" {
		return Result{}, fmt.Errorf("%w：缺少视频文件", ErrNotReady)
	}
	if len(p.Timeline.Tracks) == 0 {
		return Result{}, fmt.Errorf("%w：没有时间轴数据", ErrNotReady)
	}
	if m.mixer == nil || m.muxer == nil {
		return Result{}, errors.New("预览渲染服务未初始化")
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return Result{}, err
	}

	snap := cloneProject(p)
	key := timeline.CacheKey{}
	if m.cache != nil {
		key = m.cache.ProjectCacheKey(snap)
		keyStr := key.String()
		m.mu.Lock()
		if keyStr == m.currentKey && m.current != "" && regularFile(m.current) {
			m.mu.Unlock()
			return Result{Path: m.current, Key: keyStr, Cached: true, Budget: BudgetFor(snap.Duration)}, nil
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	if m.cancel != nil {
		m.cancel() // 取消上一次未完成的构建
	}
	buildCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	gen := m.generation + 1
	m.generation = gen
	m.currentKey = "" // 构建完成前没有可用的新预览
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		if m.generation == gen {
			m.cancel = nil
		}
		m.mu.Unlock()
	}()

	started := time.Now()
	if err := buildCtx.Err(); err != nil {
		return Result{}, err
	}

	wavPath, temporary, err := m.mixAudio(buildCtx, snap, key, gen)
	if err != nil {
		return Result{}, err
	}
	if temporary {
		defer func() { _ = os.Remove(wavPath) }()
	}

	out := filepath.Join(m.dir, fmt.Sprintf("preview-%d-%s.mp4", gen, key.String()))
	if err := m.muxAudio(buildCtx, snap, wavPath, out, onProgress); err != nil {
		_ = os.Remove(out)
		return Result{}, err
	}

	res := Result{
		Path:     out,
		Key:      key.String(),
		Duration: time.Since(started),
		Budget:   BudgetFor(snap.Duration),
	}
	m.mu.Lock()
	if gen != m.generation {
		// 构建期间出现了新请求：丢弃本次产物，不让它冒充最新结果。
		m.mu.Unlock()
		_ = os.Remove(out)
		return Result{}, context.Canceled
	}
	if m.current != "" && m.current != out {
		m.retired = append(m.retired, m.current)
	}
	m.current = out
	m.currentKey = key.String()
	m.mu.Unlock()
	return res, nil
}

// mixAudio 返回混音 WAV 的路径。缓存命中时复用缓存文件；
// 未命中时写到预览目录的临时文件并尝试放入缓存。
func (m *Manager) mixAudio(ctx context.Context, p model.Project, key timeline.CacheKey, gen uint64) (string, bool, error) {
	if m.cache != nil {
		if path, ok := m.cache.Get(key); ok {
			return path, false, nil
		}
	}
	tmp := filepath.Join(m.dir, fmt.Sprintf("mix-%d-%s.wav", gen, key.String()))
	c := timeline.NewCompiler(m.mixer, timeline.NewResolver(p.Assets))
	if err := c.CompileAudio(ctx, p.Timeline, tmp, nil); err != nil {
		_ = os.Remove(tmp)
		return "", false, err
	}
	if m.cache != nil {
		if path, err := m.cache.Put(key, tmp); err == nil {
			_ = os.Remove(tmp)
			return path, false, nil
		}
	}
	return tmp, true, nil
}

func (m *Manager) muxAudio(ctx context.Context, p model.Project, wav, out string, onProgress func(float64)) error {
	seconds := float64(p.Timeline.DurationNS) / float64(time.Second)
	if seconds <= 0 {
		seconds = p.Duration
	}
	wrap := func(r float64) {
		if onProgress != nil {
			onProgress(0.6 + 0.4*r)
		}
	}
	if pm, ok := m.muxer.(export.PreviewMuxer); ok {
		return pm.MuxPreview(ctx, p.VideoPath, wav, out, p.Timeline.DurationNS, wrap)
	}
	return m.muxer.Mux(ctx, p.VideoPath, wav, out, seconds, wrap)
}

// Cancel 取消当前构建。之后的旧结果一律作废。
func (m *Manager) Cancel() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.generation++
	m.cancel = nil
	m.currentKey = ""
	m.mu.Unlock()
}

// Cleanup 取消构建并清理全部预览临时文件。应在播放器关闭后调用：
// 先关播放器释放文件句柄，再删文件（Windows 上顺序不能反）。
func (m *Manager) Cleanup() {
	m.Cancel()
	m.mu.Lock()
	paths := append([]string(nil), m.retired...)
	if m.current != "" {
		paths = append(paths, m.current)
	}
	m.current, m.currentKey, m.retired = "", "", nil
	m.mu.Unlock()
	for _, path := range paths {
		_ = os.Remove(path)
	}
	// 兜底清理异常退出遗留的预览文件；缓存里的 WAV 不在这里删除。
	if entries, err := os.ReadDir(m.dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && (strings.HasPrefix(e.Name(), "preview-") || strings.HasPrefix(e.Name(), "mix-")) {
				_ = os.Remove(filepath.Join(m.dir, e.Name()))
			}
		}
	}
}

func regularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Size() > 0
}

// cloneProject 冻结构建输入。时间轴编辑只改 Clip/Track/Asset 等切片元素，
// 浅拷贝共享底层数组会让构建读到“半新半旧”的数据。
func cloneProject(p model.Project) model.Project {
	out := p
	out.Speakers = append([]model.Speaker(nil), p.Speakers...)
	out.Lines = append([]model.Line(nil), p.Lines...)
	out.Assets = append([]model.Asset(nil), p.Assets...)
	out.Alignments = append([]model.AlignmentRecord(nil), p.Alignments...)
	out.AudioTracks = append([]model.AudioTrack(nil), p.AudioTracks...)
	out.Timeline.Tracks = make([]model.Track, len(p.Timeline.Tracks))
	for i, tr := range p.Timeline.Tracks {
		out.Timeline.Tracks[i] = tr
		out.Timeline.Tracks[i].Clips = append([]model.Clip(nil), tr.Clips...)
	}
	return out
}
