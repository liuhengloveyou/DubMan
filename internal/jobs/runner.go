package jobs

import (
	"context"

	"DubMan/internal/engine"
)

// RunOptions 是一次模型任务在队列中的调度参数。
type RunOptions struct {
	ProjectID  string
	Key        string // 通常是 line ID；非空时同 Key 请求合并
	Priority   Priority
	ModelID    string // 非空时先经 ModelGate 换入
	ModelBytes int64  // 模型显存估计
}

// Runner 把所有引擎调用强制走队列（方案 §15.2）。
// 它每次调用都持有当前 engine.Service，避免测试或热重载替换引擎后用到旧实例。
type Runner struct {
	queue *Queue
	svc   engine.Service
	gate  *ModelGate
}

func NewRunner(q *Queue, svc engine.Service, gate *ModelGate) *Runner {
	return &Runner{queue: q, svc: svc, gate: gate}
}

func (r *Runner) request(ctx context.Context, kind Kind, opts RunOptions) Request {
	return Request{
		Kind: kind, ProjectID: opts.ProjectID, Key: opts.Key,
		Priority: opts.Priority, Ctx: ctx, Desc: string(kind),
	}
}

func (r *Runner) ensureModel(ctx context.Context, opts RunOptions, h *Handle) error {
	if r.gate == nil || opts.ModelID == "" {
		return nil
	}
	d, err := r.gate.Ensure(ctx, opts.ModelID, opts.ModelBytes)
	if err == nil {
		h.SetLoadDuration(d)
	}
	return err
}

// Synthesize 提交 TTS 任务。
func (r *Runner) Synthesize(ctx context.Context, req engine.Synthesis, opts RunOptions) ([]byte, error) {
	h, wait := SubmitValue(r.queue, r.request(ctx, KindTTS, opts),
		func(c context.Context) ([]byte, error) { return r.svc.Synthesize(c, req) })
	if err := r.ensureModel(ctx, opts, h); err != nil {
		return nil, err
	}
	return wait(ctx)
}

// Convert 提交 VC 任务。
func (r *Runner) Convert(ctx context.Context, req engine.Conversion, opts RunOptions) ([]byte, error) {
	h, wait := SubmitValue(r.queue, r.request(ctx, KindVC, opts),
		func(c context.Context) ([]byte, error) { return r.svc.Convert(c, req) })
	if err := r.ensureModel(ctx, opts, h); err != nil {
		return nil, err
	}
	return wait(ctx)
}

// Transcribe 提交 ASR 任务。
func (r *Runner) Transcribe(ctx context.Context, req engine.Transcription, opts RunOptions) (engine.Transcript, error) {
	h, wait := SubmitValue(r.queue, r.request(ctx, KindASR, opts),
		func(c context.Context) (engine.Transcript, error) { return r.svc.Transcribe(c, req) })
	if err := r.ensureModel(ctx, opts, h); err != nil {
		return engine.Transcript{}, err
	}
	return wait(ctx)
}

// Queue 返回底层队列，供 UI 显示状态、引擎崩溃时 FailAll。
func (r *Runner) Queue() *Queue { return r.queue }

// TimingsOf 返回最近一次任务的计时（调试用）。
func TimingsOf(q *Queue, id string) (Timings, bool) {
	for _, j := range q.Snapshot() {
		if j.ID == id {
			return j.Timings, true
		}
	}
	return Timings{}, false
}
