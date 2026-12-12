// Package jobs 把 ASR / TTS / VC / 源分离统一纳入一个可取消的任务队列（方案 §15）。
//
// 队列本身不知道引擎实现：调用方提交一个函数，队列负责优先级、按类型并发度、
// 重复请求合并、取消传播与耗时记录。任何调用方都不允许绕过队列直连引擎接口。
package jobs

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// ErrCoalesced 表示排队中的旧请求被同 Key 的新请求取代。
// 收到该错误的调用方不得写入任何结果。
var ErrCoalesced = errors.New("任务已被相同请求取代")

// Kind 是模型任务类型，并发度按类型配置。
type Kind string

const (
	KindASR  Kind = "asr"
	KindTTS  Kind = "tts"
	KindVC   Kind = "vc"
	KindStem Kind = "stem"
)

// Priority 越小越优先出队。
type Priority int

const (
	PriorityForeground Priority = 0 // 单句重生成、试听
	PriorityBatch      Priority = 1 // 批量生成
	PriorityBackground Priority = 2 // 后台识别
)

// Status 是任务的生命周期状态。
type Status string

const (
	StatusQueued   Status = "queued"
	StatusRunning  Status = "running"
	StatusDone     Status = "done"
	StatusFailed   Status = "failed"
	StatusCanceled Status = "canceled"
)

// DefaultConcurrency 是各类型默认并发度（方案 §15.2）。
// ASR/VC/分离共用引擎且吃显存，固定为 1；TTS 默认 2，可用 Config 调整。
func DefaultConcurrency() map[Kind]int {
	return map[Kind]int{
		KindASR: 1, KindTTS: 2, KindVC: 1, KindStem: 1,
	}
}

// Request 描述一个待提交任务。
type Request struct {
	Kind      Kind
	ProjectID string
	Key       string // 同一 Key（通常是 line ID）只保留最后一次排队请求
	Priority  Priority
	Ctx       context.Context
	Desc      string
}

// Timings 把排队、加载与推理三段耗时分开记录（方案 §15.2）。
type Timings struct {
	Queue time.Duration
	Load  time.Duration
	Run   time.Duration
	Wait  time.Duration // 从提交到结束
}

// Job 是一次任务的不可变摘要，供 UI 与持久化读取。
type Job struct {
	ID        string
	Kind      Kind
	ProjectID string
	Key       string
	Priority  Priority
	Desc      string
	Status    Status
	Err       error
	Timings   Timings
	QueuedAt  time.Time
	StartedAt time.Time
	DoneAt    time.Time
}

type task struct {
	job    Job
	fn     func(context.Context) error
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// Queue 是串行调度、并发执行的任务队列。
type Queue struct {
	mu          sync.Mutex
	waiting     []*task
	active      []*task
	concurrency map[Kind]int
	running     map[Kind]int
	closed      bool
	seq         atomic.Uint64
	history     []Job // 最近完成的 Job，供状态展示与重启诊断
}

// New 创建队列。concurrency 为 nil 时使用默认并发度。
func New(concurrency map[Kind]int) *Queue {
	if concurrency == nil {
		concurrency = DefaultConcurrency()
	}
	lim := make(map[Kind]int, len(concurrency))
	for k, v := range concurrency {
		if v > 0 {
			lim[k] = v
		} else {
			lim[k] = 1
		}
	}
	return &Queue{concurrency: lim, running: make(map[Kind]int)}
}

// SetConcurrency 调整某类型并发度；已在运行的任务不受影响。
func (q *Queue) SetConcurrency(kind Kind, n int) {
	if n < 1 {
		n = 1
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.concurrency[kind] = n
	q.scheduleLocked()
}

// Handle 用于等待结果、查询状态或取消任务。
type Handle struct {
	task *task
	q    *Queue
}

// Submit 提交任务。parent 为 nil 时使用 Background。
// fn 必须尊重 ctx：取消时尽快返回，不能写入部分结果。
func (q *Queue) Submit(req Request, fn func(context.Context) error) *Handle {
	parent := req.Ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	now := time.Now()
	t := &task{
		job: Job{
			ID:        fmt.Sprintf("job-%d", q.seq.Add(1)),
			Kind:      req.Kind,
			ProjectID: req.ProjectID,
			Key:       req.Key,
			Priority:  req.Priority,
			Desc:      req.Desc,
			Status:    StatusQueued,
			QueuedAt:  now,
		},
		fn:     fn,
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
	}

	q.mu.Lock()
	if q.closed {
		t.job.Status = StatusFailed
		t.job.Err = errors.New("任务队列已关闭")
		q.finishLocked(t)
		q.mu.Unlock()
		return &Handle{task: t, q: q}
	}
	// 同 Key 的排队任务直接作废，保留最后一次提交的载荷。
	q.coalesceLocked(t)
	q.waiting = append(q.waiting, t)
	q.scheduleLocked()
	q.mu.Unlock()

	// 父 context 取消时传播到任务，无论它正在排队还是运行。
	go func() {
		select {
		case <-parent.Done():
			q.Cancel(&Handle{task: t, q: q})
		case <-t.done:
		}
	}()
	return &Handle{task: t, q: q}
}

// SubmitValue 是带返回值的提交辅助：fn 的结果经类型断言返回。
func SubmitValue[T any](q *Queue, req Request, fn func(context.Context) (T, error)) (*Handle, func(context.Context) (T, error)) {
	var value T
	h := q.Submit(req, func(ctx context.Context) error {
		v, err := fn(ctx)
		if err == nil {
			value = v
		}
		return err
	})
	return h, func(ctx context.Context) (T, error) {
		if err := h.Wait(ctx); err != nil {
			var zero T
			return zero, err
		}
		return value, nil
	}
}

// Wait 等待任务结束；waitCtx 超时不影响任务本身。
func (h *Handle) Wait(waitCtx context.Context) error {
	if waitCtx == nil {
		waitCtx = context.Background()
	}
	select {
	case <-h.task.done:
		h.q.mu.Lock()
		defer h.q.mu.Unlock()
		return h.task.job.Err
	case <-waitCtx.Done():
		return waitCtx.Err()
	}
}

// Status 返回当前状态。
func (h *Handle) Status() Status {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	return h.task.job.Status
}

// Job 返回当前任务摘要（值拷贝）。
func (h *Handle) Job() Job {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	return h.task.job
}

// SetLoadDuration 记录模型换入耗时；由 ModelGate 在任务开始前写入。
func (h *Handle) SetLoadDuration(d time.Duration) {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	h.task.job.Timings.Load = d
}

// Cancel 取消任务。排队中的任务立即结束；运行中的任务由 fn 响应 ctx 后结束。
func (q *Queue) Cancel(h *Handle) {
	q.mu.Lock()
	t := h.task
	if t.job.Status == StatusDone || t.job.Status == StatusFailed || t.job.Status == StatusCanceled {
		q.mu.Unlock()
		return
	}
	wasRunning := t.job.Status == StatusRunning
	t.job.Status = StatusCanceled
	t.job.Err = context.Canceled
	t.cancel()
	if !wasRunning {
		q.removeWaitingLocked(t)
		q.finishLocked(t)
	}
	q.mu.Unlock()
}

// FailAll 在引擎崩溃等场景下把所有在途任务标记为失败，绝不无限等待。
func (q *Queue) FailAll(reason error) {
	if reason == nil {
		reason = errors.New("引擎异常退出")
	}
	q.mu.Lock()
	for _, t := range q.waiting {
		if t.job.Status == StatusQueued {
			t.job.Status = StatusFailed
			t.job.Err = reason
			t.cancel()
			q.finishLocked(t)
		}
	}
	q.waiting = nil
	for _, t := range q.runningTasks() {
		if t.job.Status == StatusRunning {
			t.job.Status = StatusFailed
			t.job.Err = reason
			t.cancel()
		}
	}
	q.mu.Unlock()
}

// Close 拒绝新任务并取消在途任务。
func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.FailAll(errors.New("任务队列已关闭"))
}

// Snapshot 返回最近完成的 Job（最新在前），用于状态展示与重启诊断。
func (q *Queue) Snapshot() []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Job, 0, len(q.history))
	for i := len(q.history) - 1; i >= 0; i-- {
		out = append(out, q.history[i])
	}
	return out
}

// runningTasks 收集运行中的任务（调用方持有 q.mu）。
func (q *Queue) runningTasks() []*task {
	// running 本身只计数，任务列表从等待集合之外无法反查，因此队列额外维护。
	return append([]*task(nil), q.active...)
}

// coalesceLocked 作废同 Kind + Key 的排队任务。
func (q *Queue) coalesceLocked(incoming *task) {
	if incoming.job.Key == "" {
		return
	}
	kept := q.waiting[:0]
	for _, t := range q.waiting {
		if t.job.Kind == incoming.job.Kind && t.job.Key == incoming.job.Key {
			t.job.Status = StatusCanceled
			t.job.Err = ErrCoalesced
			t.cancel()
			q.finishLocked(t)
			continue
		}
		kept = append(kept, t)
	}
	q.waiting = kept
}

// scheduleLocked 按优先级出队，直到各类型都达到并发上限。
func (q *Queue) scheduleLocked() {
	sort.SliceStable(q.waiting, func(i, j int) bool {
		a, b := q.waiting[i], q.waiting[j]
		if a.job.Priority != b.job.Priority {
			return a.job.Priority < b.job.Priority
		}
		return a.job.QueuedAt.Before(b.job.QueuedAt)
	})
	for _, t := range q.waiting {
		if t.job.Status != StatusQueued {
			continue
		}
		kind := t.job.Kind
		if q.running[kind] >= q.concurrency[kind] {
			continue
		}
		q.running[kind]++
		q.active = append(q.active, t)
		t.job.Status = StatusRunning
		t.job.StartedAt = time.Now()
		t.job.Timings.Queue = t.job.StartedAt.Sub(t.job.QueuedAt)
		go q.execute(t)
	}
	q.waiting = filterQueued(q.waiting)
}

func filterQueued(in []*task) []*task {
	out := in[:0]
	for _, t := range in {
		if t.job.Status == StatusQueued {
			out = append(out, t)
		}
	}
	return out
}

func (q *Queue) execute(t *task) {
	err := t.fn(t.ctx)
	q.mu.Lock()
	switch {
	case t.job.Status == StatusCanceled || t.job.Status == StatusFailed:
		// Cancel / FailAll 已设置真实原因，fn 的 ctx 错误不覆盖。
	case err == nil:
		t.job.Status = StatusDone
	case errors.Is(err, context.Canceled) && t.ctx.Err() != nil:
		t.job.Status = StatusCanceled
		t.job.Err = context.Canceled
	default:
		t.job.Status = StatusFailed
		t.job.Err = err
	}
	q.removeActiveLocked(t)
	q.running[t.job.Kind]--
	t.job.DoneAt = time.Now()
	t.job.Timings.Run = t.job.DoneAt.Sub(t.job.StartedAt)
	t.job.Timings.Wait = t.job.DoneAt.Sub(t.job.QueuedAt)
	if len(q.history) >= 200 {
		q.history = q.history[1:]
	}
	q.history = append(q.history, t.job)
	q.finishLocked(t)
	q.scheduleLocked()
	q.mu.Unlock()
}

// removeWaitingLocked 从等待队列移除任务。
func (q *Queue) removeWaitingLocked(target *task) {
	kept := q.waiting[:0]
	for _, t := range q.waiting {
		if t != target {
			kept = append(kept, t)
		}
	}
	q.waiting = kept
}

func (q *Queue) removeActiveLocked(target *task) {
	kept := q.active[:0]
	for _, t := range q.active {
		if t != target {
			kept = append(kept, t)
		}
	}
	q.active = kept
}

// finishLocked 结束任务并唤醒等待者；幂等。
func (q *Queue) finishLocked(t *task) {
	t.once.Do(func() {
		t.cancel()
		close(t.done)
	})
}
