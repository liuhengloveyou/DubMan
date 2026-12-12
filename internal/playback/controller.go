package playback

import (
	"context"
	"errors"
	"sync"

	"github.com/egoist/mygo/audio"

	"DubMan/player"
)

// Mode 表示当前播放的用途，UI 据此决定如何展示传输控件。
type Mode int

const (
	ModeNone Mode = iota
	ModeVideo       // 视频主播放（画面由 UI 组件承载）
	ModeTimeline    // 时间轴配音预览（视频 + 混音）
	ModeAudioPreview
)

// State 是播放控制器对外暴露的生命周期状态。
type State int

const (
	StateIdle State = iota
	StatePreparing
	StatePlaying
	StatePaused
	StateStopping
	StateError
)

// Snapshot 是一次状态快照，UI 只读它来更新显示，不再自行维护播放状态。
type Snapshot struct {
	State      State
	Mode       Mode
	PositionNS int64
	DurationNS int64
	Err        error

	// Generation 标识产生该快照的会话。UI 在异步回调里用它判断通知是否过期：
	// 旧会话的“结束”通知晚于新会话到达时，应忽略而不是清掉新会话状态。
	Generation uint64
}

// Playing 报告是否处于正在播放状态。
func (s Snapshot) Playing() bool { return s.State == StatePlaying }

// Controller 是唯一的播放控制入口。它保证：
//   - 任意时刻只有一个后端会话；新的播放会先彻底停止旧会话。
//   - 每次会话有独立 generation，旧会话的结束回调不会污染新会话。
//   - Stop / Close 执行完整清理（取消、停止、注销回调、关闭、递增 generation）。
//   - 暂停、恢复、Seek 等控制命令统一经由此处，不依赖 UI 响应式监听器。
type Controller struct {
	mu sync.Mutex

	generation uint64

	state State
	mode  Mode
	err   error

	// sessionKey 标识当前会话绑定的逻辑源（如配音音轨 ID）。
	// 视频跟随时用它判断能否复用会话，避免每次位置变化都重建播放器。
	sessionKey string

	backend Backend
	factory func() Backend

	cancel   context.CancelFunc
	offEnd   func()
	onChange func(Snapshot)
}

// New 创建一个控制器。factory 每次会话生成一个新的后端实例，
// 保证会话之间不共享播放器状态。
func New(factory func() Backend) *Controller {
	return &Controller{state: StateIdle, factory: factory}
}

// SetOnChange 注册状态变化通知（供 UI 刷新）。回调在持有内部锁之外调用。
func (c *Controller) SetOnChange(fn func(Snapshot)) {
	c.mu.Lock()
	c.onChange = fn
	c.mu.Unlock()
}

// Snapshot 返回当前状态快照。
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

// ActivePlayer 返回当前会话的底层音频播放器，供 UI 作为镜像读取。
// 若当前后端不是 AudioBackend 或没有会话，返回 nil。
// 注意：不要直接控制返回的播放器，所有播放行为必须经由 Controller。
func (c *Controller) ActiveMediaPlayer() *player.Player {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	if b, ok := backend.(*PlayerBackend); ok {
		return b.Player()
	}
	return nil
}

func (c *Controller) ActivePlayer() *audio.Player {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	if b, ok := backend.(*AudioBackend); ok {
		return b.Player()
	}
	return nil
}

func (c *Controller) snapshotLocked() Snapshot {
	s := Snapshot{State: c.state, Mode: c.mode, Err: c.err, Generation: c.generation}
	if c.backend != nil {
		s.PositionNS = c.backend.PositionNS()
		s.DurationNS = c.backend.DurationNS()
	}
	return s
}

// PlayAudio 播放一段独立音频（TTS / VC / 样本 / 整轨试听）。
// 它会先停止任何正在进行的会话，确保同一时间只有一路声音。
func (c *Controller) PlayAudio(ctx context.Context, path string) error {
	return c.start(ctx, "", ModeAudioPreview, Source{AudioPath: path}, 0)
}

// PlayVideo starts one libmpv session for the video and all available external audio tracks.
// The selected business track ID is resolved against the live libmpv track-list.
func (c *Controller) PlayVideo(ctx context.Context, source Source, positionNS int64) error {
	return c.start(ctx, "", ModeVideo, source, positionNS)
}

// SelectAudioTrack changes the selected embedded/external track without reopening media.
func (c *Controller) SelectAudioTrack(id string) error {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	selector, ok := backend.(interface{ SelectAudioTrack(string) error })
	if !ok {
		return errors.New("当前播放后端不支持音轨切换")
	}
	return selector.SelectAudioTrack(id)
}

// PlayTimeline 播放一条时间轴的混音结果，可从指定位置开始。
func (c *Controller) PlayTimeline(ctx context.Context, source Source, positionNS int64) error {
	return c.start(ctx, "", ModeTimeline, source, positionNS)
}

// SyncTimeline 让视频跟随的配音会话与视频位置保持同步。
// key 标识配音源（音轨 ID）：key 不变且会话仍在播放/暂停时复用现有后端，
// 小偏差通过保音高速率微调缓慢校正；超过 driftNS 才 Seek；key 变化则重建会话。
// 视频是主时钟，positionNS 来自视频当前位置。
func (c *Controller) SyncTimeline(ctx context.Context, key string, source Source, positionNS, driftNS int64) error {
	c.mu.Lock()
	if c.sessionKey == key && c.sessionKey != "" &&
		(c.state == StatePlaying || c.state == StatePaused) {
		backend := c.backend
		state := c.state
		c.mu.Unlock()
		if backend == nil { return nil }
		pos := backend.PositionNS()

		// 暂停态只记录位置，不做 Seek：恢复时由 Resume 前的显式 Seek 对齐。
		if state == StatePaused { return nil }
		if driftNS < 0 { driftNS = 0 }
		diff := positionNS - pos // 正数表示视频领先，音频需要稍微加速。
		absDiff := diff
		if absDiff < 0 { absDiff = -absDiff }
		if absDiff > driftNS {
			if err := backend.SetRate(1); err != nil { return err }
			return backend.SeekNS(positionNS)
		}
		// 在阈值内不做硬 Seek，而是在 5 秒窗口内缓慢追齐；
		// 速度限制在 ±2%，且 AudioBackend 使用保音高 time-stretch。
		rate := 1 + float64(diff)/float64(5_000_000_000)
		if absDiff < 5_000_000 { rate = 1 }
		if rate < 0.98 { rate = 0.98 }
		if rate > 1.02 { rate = 1.02 }
		return backend.SetRate(rate)
	}
	c.mu.Unlock()
	return c.start(ctx, key, ModeTimeline, source, positionNS)
}

// InSession 报告当前会话是否为指定 key，且处于可跟随状态。
func (c *Controller) InSession(key string) bool {
	if key == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionKey == key && c.sessionKey != "" &&
		(c.state == StatePlaying || c.state == StatePaused)
}

func (c *Controller) start(ctx context.Context, key string, mode Mode, source Source, positionNS int64) error {
	c.mu.Lock()
	old := c.detachLocked()

	gen := c.generation
	c.state = StatePreparing
	c.mode = mode
	c.sessionKey = key
	c.err = nil

	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel

	var backend Backend
	if c.factory != nil {
		backend = c.factory()
	} else if source.VideoPath != "" {
		backend = NewPlayerBackend()
	} else {
		backend = NewAudioBackend()
	}
	c.backend = backend
	c.mu.Unlock()
	cleanupSession(old)

	if err := backend.Open(runCtx, source); err != nil {
		c.fail(gen, err)
		return err
	}
	if source.SelectedAudioTrack != "" {
		selector, ok := backend.(interface{ SelectAudioTrack(string) error })
		if !ok {
			err := errors.New("当前播放后端不支持音轨选择")
			c.fail(gen, err)
			return err
		}
		if err := selector.SelectAudioTrack(source.SelectedAudioTrack); err != nil {
			c.fail(gen, err)
			return err
		}
	}

	// 结束回调捕获本次 generation：只有当前会话才能把自己的结束写回状态。
	// 注册后必须在锁内保存注销函数，供会话清理时注销。
	off := backend.OnEnd(func() { c.onPlaybackEnd(gen) })
	c.mu.Lock()
	if gen != c.generation {
		c.mu.Unlock()
		off()
		return nil
	}
	c.offEnd = off
	c.mu.Unlock()

	if err := backend.SetVolume(1); err != nil {
		c.fail(gen, err)
		return err
	}
	if positionNS > 0 {
		if err := backend.SeekNS(positionNS); err != nil {
			c.fail(gen, err)
			return err
		}
	}
	if !source.StartPaused {
		if err := backend.Play(); err != nil {
			c.fail(gen, err)
			return err
		}
	}

	c.mu.Lock()
	if gen != c.generation {
		c.mu.Unlock()
		return nil
	}
	if source.StartPaused {
		c.state = StatePaused
	} else {
		c.state = StatePlaying
	}
	snap := c.snapshotLocked()
	fn := c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
	return nil
}

// Pause 暂停当前会话。
func (c *Controller) Pause() error {
	c.mu.Lock()
	if c.state != StatePlaying || c.backend == nil {
		c.mu.Unlock()
		return nil
	}
	gen := c.generation
	backend := c.backend
	c.mu.Unlock()

	if err := backend.Pause(); err != nil {
		c.fail(gen, err)
		return err
	}
	c.mu.Lock()
	if gen == c.generation && c.state == StatePlaying {
		c.state = StatePaused
	}
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
	return nil
}

// Resume 恢复被暂停的会话。
func (c *Controller) Resume() error {
	c.mu.Lock()
	if c.state != StatePaused || c.backend == nil {
		c.mu.Unlock()
		return nil
	}
	gen := c.generation
	backend := c.backend
	c.mu.Unlock()

	if err := backend.Play(); err != nil {
		c.fail(gen, err)
		return err
	}
	c.mu.Lock()
	if gen == c.generation && c.state == StatePaused {
		c.state = StatePlaying
	}
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
	return nil
}

// Seek 把当前会话跳到指定位置（纳秒）。
func (c *Controller) SeekNS(positionNS int64) error {
	c.mu.Lock()
	backend := c.backend
	gen := c.generation
	c.mu.Unlock()
	if backend == nil { return nil }
	if err := backend.SetRate(1); err != nil { return err }
	if err := backend.SeekNS(positionNS); err != nil {
		c.fail(gen, err)
		return err
	}
	return nil
}

// SetVolume 调整当前会话音量。
func (c *Controller) SetVolume(volume float64) error {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	if backend == nil {
		return nil
	}
	return backend.SetVolume(volume)
}

// SetMuted 静音/取消静音当前会话。
func (c *Controller) SetMuted(muted bool) error {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	if backend == nil {
		return nil
	}
	return backend.SetMuted(muted)
}

// Stop 停止当前会话并回到 Idle。可在任意时刻调用，包括没有会话时。
func (c *Controller) Stop() {
	c.mu.Lock()
	resources := c.detachLocked()
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	cleanupSession(resources)
	if fn != nil {
		fn(snap)
	}
}

// Close 关闭控制器，释放当前会话。之后的调用不应再依赖该控制器。
func (c *Controller) Close() {
	c.Stop()
	c.mu.Lock()
	c.onChange = nil
	c.mu.Unlock()
}

// onPlaybackEnd 由后端在播放到末尾时调用。generation 不匹配时直接忽略，
// 防止上一次播放的结束回调修改新会话的状态。
func (c *Controller) onPlaybackEnd(gen uint64) {
	c.mu.Lock()
	if gen != c.generation || c.state == StateIdle {
		c.mu.Unlock()
		return
	}
	// 自然结束时先摘除会话，再在锁外释放后端，避免结束回调重入死锁。
	resources := c.detachLocked()
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	cleanupSession(resources)
	if fn != nil {
		fn(snap)
	}
}

// fail 记录错误并回到 Error，清理当前后端；受 generation 保护。
// state 保留为 Error 供 UI 读取错误，但后端资源已经释放。
func (c *Controller) fail(gen uint64, err error) {
	c.mu.Lock()
	if gen != c.generation {
		c.mu.Unlock()
		return
	}
	// 先摘除当前会话并递增 generation，再在锁外释放资源，最后保留 Error 状态。
	resources := c.detachLocked()
	c.state = StateError
	c.err = err
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	cleanupSession(resources)
	if fn != nil {
		fn(snap)
	}
}

// sessionResources 是从 Controller 摘除、等待在锁外释放的一组会话资源。
type sessionResources struct {
	cancel  context.CancelFunc
	offEnd  func()
	backend Backend
}

// detachLocked 只修改控制器状态并摘除资源，不调用任何后端代码。
// 调用者必须持有 c.mu；返回值必须在解锁后交给 cleanupSession。
func (c *Controller) detachLocked() sessionResources {
	r := sessionResources{cancel: c.cancel, offEnd: c.offEnd, backend: c.backend}
	c.cancel, c.offEnd, c.backend = nil, nil, nil
	c.state = StateIdle
	c.mode = ModeNone
	c.sessionKey = ""
	c.err = nil
	c.generation++
	return r
}

// cleanupSession 执行可能触发回调或等待设备线程的资源释放，必须在锁外调用。
func cleanupSession(r sessionResources) {
	if r.cancel != nil { r.cancel() }
	if r.offEnd != nil { r.offEnd() }
	if r.backend != nil {
		_ = r.backend.Stop()
		_ = r.backend.Close()
	}
}
