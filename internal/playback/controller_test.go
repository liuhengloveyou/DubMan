package playback

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// fakeBackend 是可编程的假后端，记录生命周期事件并可手动触发结束回调。
type fakeBackend struct {
	mu sync.Mutex

	opened  int
	played  int
	paused  int
	stopped int
	closed  int
	seeks   []int64
	rates   []float64

	endFn   func()
	endOffs int
	onStop  func()

	openErr  error
	playErr  error
	duration int64
	position int64
}

func (f *fakeBackend) Open(ctx context.Context, source Source) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened++
	return f.openErr
}
func (f *fakeBackend) Play() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.played++
	return f.playErr
}
func (f *fakeBackend) Pause() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused++
	return nil
}
func (f *fakeBackend) Stop() error {
	f.mu.Lock()
	f.stopped++
	fn := f.onStop
	f.mu.Unlock()
	if fn != nil { fn() }
	return nil
}
func (f *fakeBackend) SeekNS(n int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seeks = append(f.seeks, n)
	f.position = n
	return nil
}
func (f *fakeBackend) PositionNS() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.position
}
func (f *fakeBackend) DurationNS() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.duration
}
func (f *fakeBackend) SetVolume(float64) error { return nil }
func (f *fakeBackend) SetMuted(bool) error     { return nil }
func (f *fakeBackend) SetRate(rate float64) error { f.mu.Lock(); f.rates = append(f.rates, rate); f.mu.Unlock(); return nil }
func (f *fakeBackend) OnEnd(fn func()) func() {
	f.mu.Lock()
	f.endFn = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.endOffs++
		f.endFn = nil
		f.mu.Unlock()
	}
}
func (f *fakeBackend) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}
func (f *fakeBackend) fireEnd() {
	f.mu.Lock()
	fn := f.endFn
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// newFakeController 返回控制器以及按顺序创建的假后端列表。
func newFakeController() (*Controller, *[]*fakeBackend) {
	var backends []*fakeBackend
	c := New(func() Backend {
		b := &fakeBackend{}
		backends = append(backends, b)
		return b
	})
	return c, &backends
}

func TestPlayAudioEndsToIdle(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil {
		t.Fatal(err)
	}
	if s := c.Snapshot(); s.State != StatePlaying || s.Mode != ModeAudioPreview {
		t.Fatalf("after play = %+v", s)
	}
	(*bs)[0].fireEnd()
	if s := c.Snapshot(); s.State != StateIdle {
		t.Fatalf("after end = %+v, want Idle", s)
	}
}

// 场景：连续启动两个播放任务，旧任务必须被停止且注销回调。
func TestSecondPlayStopsFirst(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil {
		t.Fatal(err)
	}
	first := (*bs)[0]
	if err := c.PlayAudio(context.Background(), "b.wav"); err != nil {
		t.Fatal(err)
	}
	if first.stopped == 0 || first.closed == 0 {
		t.Fatalf("first backend not stopped/closed: %+v", first)
	}
	if first.endOffs == 0 {
		t.Fatal("first backend end callback not unregistered")
	}
	if len(*bs) != 2 || (*bs)[1].played != 1 {
		t.Fatalf("second backend not playing: %d backends", len(*bs))
	}
	if s := c.Snapshot(); s.State != StatePlaying {
		t.Fatalf("state after second play = %+v", s)
	}
}

// 场景：旧任务结束回调晚于新任务，不能修改新任务状态。
func TestStaleEndCallbackDoesNotAffectCurrent(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil {
		t.Fatal(err)
	}
	first := (*bs)[0]
	if err := c.PlayAudio(context.Background(), "b.wav"); err != nil {
		t.Fatal(err)
	}
	// 直接调用旧后端保存的回调，模拟迟到的结束事件。
	first.mu.Lock()
	oldFn := first.endFn
	first.mu.Unlock()
	if oldFn != nil {
		oldFn() // 即使 off() 已把 endFn 置空，仍持有旧引用
	}
	if s := c.Snapshot(); s.State != StatePlaying {
		t.Fatalf("stale callback corrupted current session: %+v", s)
	}
	// 当前会话正常结束仍应回到 Idle。
	(*bs)[1].fireEnd()
	if s := c.Snapshot(); s.State != StateIdle {
		t.Fatalf("current end did not go Idle: %+v", s)
	}
}

// 场景：播放中途停止，输出立即停止且状态回到 Idle。
func TestStopIsImmediate(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil {
		t.Fatal(err)
	}
	c.Stop()
	b := (*bs)[0]
	if b.stopped != 1 || b.closed != 1 {
		t.Fatalf("stop not propagated: %+v", b)
	}
	if s := c.Snapshot(); s.State != StateIdle || s.Mode != ModeNone {
		t.Fatalf("after stop = %+v", s)
	}
	// Stop 后再来的结束回调不应把状态改回 Playing。
	b.fireEnd()
	if s := c.Snapshot(); s.State != StateIdle {
		t.Fatalf("callback after stop changed state: %+v", s)
	}
}

// 场景：暂停/恢复/Seek 统一经控制器，且产生对应的后端调用。
func TestPauseResumeSeek(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil {
		t.Fatal(err)
	}
	b := (*bs)[0]
	b.duration = 10_000_000_000

	if err := c.Pause(); err != nil {
		t.Fatal(err)
	}
	if s := c.Snapshot(); s.State != StatePaused || b.paused != 1 {
		t.Fatalf("pause failed: state=%+v paused=%d", s, b.paused)
	}
	if err := c.Resume(); err != nil {
		t.Fatal(err)
	}
	if s := c.Snapshot(); s.State != StatePlaying || b.played != 2 {
		t.Fatalf("resume failed: state=%+v played=%d", s, b.played)
	}
	if err := c.SeekNS(3_000_000_000); err != nil {
		t.Fatal(err)
	}
	if len(b.seeks) == 0 || b.seeks[0] != 3_000_000_000 {
		t.Fatalf("seek not applied: %+v", b.seeks)
	}
	if s := c.Snapshot(); s.PositionNS != 3_000_000_000 || s.DurationNS != 10_000_000_000 {
		t.Fatalf("snapshot position/duration wrong: %+v", s)
	}
}

// 场景：Open 失败应进入 Error 状态而不是卡在 Preparing。
func TestOpenFailureSetsError(t *testing.T) {
	boom := errors.New("open failed")
	c, _ := newFakeController()
	_ = boom
	// 用自定义 factory 注入打开失败的后端。
	c = New(func() Backend { return &fakeBackend{openErr: errors.New("open failed")} })
	if err := c.PlayAudio(context.Background(), "a.wav"); err == nil {
		t.Fatal("expected error")
	}
	if s := c.Snapshot(); s.State != StateError || s.Err == nil {
		t.Fatalf("open failure state = %+v", s)
	}
}

// 场景：新会话覆盖旧会话后，旧 generation 的结束回调不会误伤。
// 快速连续播放不同文件多轮，控制器状态始终与最后一次一致。
func TestRapidSwitchStaysConsistent(t *testing.T) {
	c, bs := newFakeController()
	for i := 0; i < 5; i++ {
		if err := c.PlayAudio(context.Background(), "clip.wav"); err != nil {
			t.Fatal(err)
		}
	}
	last := (*bs)[len(*bs)-1]
	if s := c.Snapshot(); s.State != StatePlaying {
		t.Fatalf("after rapid switch = %+v", s)
	}
	last.fireEnd()
	if s := c.Snapshot(); s.State != StateIdle {
		t.Fatalf("last session end = %+v", s)
	}
}

// 场景：SetOnChange 在状态变化时收到通知。
func TestOnChangeNotified(t *testing.T) {
	c, bs := newFakeController()
	var snaps []Snapshot
	c.SetOnChange(func(s Snapshot) { snaps = append(snaps, s) })
	c.PlayAudio(context.Background(), "a.wav")
	(*bs)[0].fireEnd()
	if len(snaps) < 2 {
		t.Fatalf("expected play + end notifications, got %d", len(snaps))
	}
	if snaps[len(snaps)-1].State != StateIdle {
		t.Fatalf("last notification = %+v", snaps[len(snaps)-1])
	}
}


// Stop 期间后端可能同步完成一个已在途的结束回调；控制器不能持锁调用 Stop/Close。
func TestStopCleansBackendOutsideControllerLock(t *testing.T) {
	c, bs := newFakeController()
	if err := c.PlayAudio(context.Background(), "a.wav"); err != nil { t.Fatal(err) }
	b := (*bs)[0]
	b.mu.Lock()
	b.onStop = b.endFn // 模拟注销前已经进入设备线程的回调
	b.mu.Unlock()
	c.Stop()
	if got := c.Snapshot(); got.State != StateIdle { t.Fatalf("state after stop = %+v", got) }
	if b.stopped != 1 || b.closed != 1 { t.Fatalf("backend cleanup incomplete: %+v", b) }
}


func TestPlayVideoCanOpenPausedAndResume(t *testing.T) {
	c, backends := newFakeController()
	source := Source{VideoPath: "movie.mp4", StartPaused: true}
	if err := c.PlayVideo(context.Background(), source, 2_000_000_000); err != nil {
		t.Fatal(err)
	}
	if got := c.Snapshot(); got.State != StatePaused || got.Mode != ModeVideo {
		t.Fatalf("opened session = %+v, want paused video", got)
	}
	b := (*backends)[0]
	if b.played != 0 {
		t.Fatalf("paused open started backend %d times", b.played)
	}
	if len(b.seeks) != 1 || b.seeks[0] != 2_000_000_000 {
		t.Fatalf("initial seek = %v", b.seeks)
	}
	if err := c.Resume(); err != nil {
		t.Fatal(err)
	}
	if got := c.Snapshot(); got.State != StatePlaying {
		t.Fatalf("after resume = %+v", got)
	}
	if b.played != 1 {
		t.Fatalf("resume called Play %d times, want 1", b.played)
	}
}

type observableBackend struct {
	*fakeBackend
	stateChange func()
}

func (b *observableBackend) OnStateChange(fn func()) func() {
	b.mu.Lock()
	b.stateChange = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.stateChange = nil
		b.mu.Unlock()
	}
}

func (b *observableBackend) fireStateChange(position int64) {
	b.mu.Lock()
	b.position = position
	fn := b.stateChange
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func TestBackendPositionChangesRefreshControllerSnapshot(t *testing.T) {
	backend := &observableBackend{fakeBackend:&fakeBackend{}}
	c := New(func() Backend { return backend })
	var snapshots []Snapshot
	c.SetOnChange(func(s Snapshot) { snapshots = append(snapshots, s) })

	if err := c.PlayVideo(context.Background(), Source{VideoPath:"movie.mp4",StartPaused:true}, 0); err != nil {
		t.Fatal(err)
	}
	before := len(snapshots)
	backend.fireStateChange(420_000_000)
	if len(snapshots) != before+1 {
		t.Fatalf("state change notifications = %d, want %d", len(snapshots), before+1)
	}
	if got := snapshots[len(snapshots)-1].PositionNS; got != 420_000_000 {
		t.Fatalf("position snapshot = %d, want 420000000", got)
	}

	c.Stop()
	afterStop := len(snapshots)
	backend.fireStateChange(900_000_000)
	if len(snapshots) != afterStop {
		t.Fatalf("stale backend notification escaped after Stop: %d -> %d", afterStop, len(snapshots))
	}
}
