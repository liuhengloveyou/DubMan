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

	backend Backend
	factory func() Backend

	cancel   context.CancelFunc
	offEnd   func()
	offState func()
	onChange func(Snapshot)
}

// New 创建一个控制器。factory 每次会话生成一个新的后端实例，
// 保证会话之间不共享播放器状态。
func New(factory func() Backend) *Controller {
	return &Controller{state: StateIdle, factory: factory}
}

// SetOnChange 注册播放状态与媒体时钟通知（供 UI 刷新）。
// Player 后端会按节流频率转发 time-pos 更新；回调始终在持有内部锁之外调用。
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
	return c.start(ctx, ModeAudioPreview, Source{AudioPath: path}, 0)
}

// PlayVideo starts one libmpv session for the video and all available external audio tracks.
// The selected business track ID is resolved against the live libmpv track-list.
func (c *Controller) PlayVideo(ctx context.Context, source Source, positionNS int64) error {
	return c.start(ctx, ModeVideo, source, positionNS)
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

// UpdateAudioTracks applies external audio additions/removals/replacements in the active video session.
func (c *Controller) UpdateAudioTracks(tracks []AudioTrackSource) error {
	c.mu.Lock()
	backend := c.backend
	c.mu.Unlock()
	updater, ok := backend.(interface{ UpdateAudioTracks([]AudioTrackSource) error })
	if !ok {
		return errors.New("当前播放后端不支持动态音轨更新")
	}
	return updater.UpdateAudioTracks(tracks)
}

func (c *Controller) start(ctx context.Context, mode Mode, source Source, positionNS int64) error {
	c.mu.Lock()
	old := c.detachLocked()

	gen := c.generation
	c.state = StatePreparing
	c.mode = mode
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

	// 后端状态通知包括 libmpv 的 time-pos 更新，用于刷新时间轴播放头。
	// 两类回调都捕获本次 generation，旧会话的迟到通知不会污染新会话。
	offState := func() {}
	if observer, ok := backend.(interface{ OnStateChange(func()) func() }); ok {
		offState = observer.OnStateChange(func() { c.onBackendStateChange(gen) })
	}
	off := backend.OnEnd(func() { c.onPlaybackEnd(gen) })
	c.mu.Lock()
	if gen != c.generation {
		c.mu.Unlock()
		off()
		offState()
		return nil
	}
	c.offEnd = off
	c.offState = offState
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
// onBackendStateChange forwards position/duration/state changes from the active
// backend. PlayerBackend uses libmpv's throttled time-pos notifications so the
// timeline playhead follows the same media clock as the video and audio tracks.
func (c *Controller) onBackendStateChange(gen uint64) {
	c.mu.Lock()
	if gen != c.generation || c.backend == nil {
		c.mu.Unlock()
		return
	}
	snap, fn := c.snapshotLocked(), c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(snap)
	}
}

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
	cancel   context.CancelFunc
	offEnd   func()
	offState func()
	backend  Backend
}

// detachLocked 只修改控制器状态并摘除资源，不调用任何后端代码。
// 调用者必须持有 c.mu；返回值必须在解锁后交给 cleanupSession。
func (c *Controller) detachLocked() sessionResources {
	r := sessionResources{cancel: c.cancel, offEnd: c.offEnd, offState: c.offState, backend: c.backend}
	c.cancel, c.offEnd, c.offState, c.backend = nil, nil, nil, nil
	c.state = StateIdle
	c.mode = ModeNone
	c.err = nil
	c.generation++
	return r
}

// cleanupSession 执行可能触发回调或等待设备线程的资源释放，必须在锁外调用。
func cleanupSession(r sessionResources) {
	if r.cancel != nil {
		r.cancel()
	}
	if r.offState != nil {
		r.offState()
	}
	if r.offEnd != nil {
		r.offEnd()
	}
	if r.backend != nil {
		_ = r.backend.Stop()
		_ = r.backend.Close()
	}
}
