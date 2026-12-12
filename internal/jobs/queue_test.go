package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func waitStatus(t *testing.T, h *Handle, want Status) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.Status() == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("status = %s, want %s", h.Status(), want)
}

func TestConcurrencyPerKind(t *testing.T) {
	q := New(map[Kind]int{KindTTS: 1, KindASR: 2})
	release := make(chan struct{})
	started := make(chan int, 4)
	var n int
	var mu sync.Mutex
	fn := func(context.Context) error {
		mu.Lock()
		n++
		id := n
		mu.Unlock()
		started <- id
		<-release
		return nil
	}
	h1 := q.Submit(Request{Kind: KindTTS}, fn)
	h2 := q.Submit(Request{Kind: KindTTS}, fn)
	h3 := q.Submit(Request{Kind: KindASR}, fn)
	h4 := q.Submit(Request{Kind: KindASR}, fn)

	// TTS 并发 1：只应启动一个；ASR 并发 2：两个都启动。
	deadline := time.Now().Add(2 * time.Second)
	for len(started) < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(started) != 3 {
		t.Fatalf("started = %d, want 3", len(started))
	}
	waitStatus(t, h2, StatusQueued)
	close(release)
	for _, h := range []*Handle{h1, h2, h3, h4} {
		if err := h.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPriorityOrdering(t *testing.T) {
	q := New(map[Kind]int{KindTTS: 1})
	release := make(chan struct{})
	order := make(chan string, 3)
	submit := func(name string, p Priority) *Handle {
		return q.Submit(Request{Kind: KindTTS, Priority: p, Desc: name}, func(context.Context) error {
			order <- name
			<-release
			return nil
		})
	}
	batch := submit("batch", PriorityBatch)
	foreground := submit("foreground", PriorityForeground)
	background := submit("background", PriorityBackground)
	if got := <-order; got != "batch" {
		t.Fatalf("first = %s, want batch", got)
	}
	close(release)
	if err := batch.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := <-order; got != "foreground" {
		t.Fatalf("second = %s, want foreground", got)
	}
	if err := foreground.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := <-order; got != "background" {
		t.Fatalf("third = %s, want background", got)
	}
	if err := background.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCoalesceQueuedJob(t *testing.T) {
	// 运行中的任务不被合并；后续同 Key 请求排队执行。
	q := New(map[Kind]int{KindTTS: 1})
	release := make(chan struct{})
	started := make(chan string, 2)
	old := q.Submit(Request{Kind: KindTTS, Key: "line-7"}, func(context.Context) error {
		started <- "old"
		<-release
		return nil
	})
	waitStatus(t, old, StatusRunning)
	newer := q.Submit(Request{Kind: KindTTS, Key: "line-7"}, func(context.Context) error {
		started <- "new"
		return nil
	})
	waitStatus(t, newer, StatusQueued)
	close(release)
	if err := old.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := newer.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := <-started; got != "old" {
		t.Fatalf("first started = %s", got)
	}
	if got := <-started; got != "new" {
		t.Fatalf("second started = %s", got)
	}

	// 两个都还在排队时，旧请求必须被合并掉，保留最后一次参数。
	q2 := New(map[Kind]int{KindTTS: 1})
	blockerRelease := make(chan struct{})
	blocker := q2.Submit(Request{Kind: KindTTS}, func(context.Context) error {
		<-blockerRelease
		return nil
	})
	waitStatus(t, blocker, StatusRunning)
	a := q2.Submit(Request{Kind: KindTTS, Key: "line-9"}, func(context.Context) error { return nil })
	b := q2.Submit(Request{Kind: KindTTS, Key: "line-9"}, func(context.Context) error { return nil })
	if err := a.Wait(context.Background()); !errors.Is(err, ErrCoalesced) {
		t.Fatalf("coalesced err = %v, want ErrCoalesced", err)
	}
	close(blockerRelease)
	if err := blocker.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(context.Background()); err != nil {
		t.Fatalf("new request err = %v", err)
	}
}

func TestCancelRunningAndQueued(t *testing.T) {
	q := New(map[Kind]int{KindVC: 1})
	entered := make(chan struct{})
	release := make(chan struct{})
	running := q.Submit(Request{Kind: KindVC}, func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	<-entered
	queued := q.Submit(Request{Kind: KindVC}, func(context.Context) error {
		t.Error("取消后排队的任务不应执行")
		return nil
	})
	q.Cancel(running)
	q.Cancel(queued)
	if err := running.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("running err = %v", err)
	}
	if err := queued.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("queued err = %v", err)
	}
	_ = release
}

func TestParentContextCancellation(t *testing.T) {
	q := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	h := q.Submit(Request{Kind: KindASR, Ctx: ctx}, func(c context.Context) error {
		close(started)
		<-c.Done()
		return c.Err()
	})
	<-started
	cancel()
	if err := h.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
}

func TestFailAll(t *testing.T) {
	q := New(map[Kind]int{KindTTS: 1})
	started := make(chan struct{})
	reason := errors.New("engine exited: code 2")
	h := q.Submit(Request{Kind: KindTTS}, func(c context.Context) error {
		close(started)
		<-c.Done()
		return c.Err()
	})
	<-started
	queued := q.Submit(Request{Kind: KindTTS}, func(context.Context) error { return nil })
	q.FailAll(reason)
	if err := h.Wait(context.Background()); !errors.Is(err, reason) {
		t.Fatalf("running err = %v, want %v", err, reason)
	}
	if err := queued.Wait(context.Background()); !errors.Is(err, reason) {
		t.Fatalf("queued err = %v, want %v", err, reason)
	}
	if h.Job().Status != StatusFailed {
		t.Fatalf("status = %s, want failed", h.Job().Status)
	}
}

func TestTimingsRecorded(t *testing.T) {
	q := New(nil)
	h := q.Submit(Request{Kind: KindTTS}, func(context.Context) error {
		time.Sleep(5 * time.Millisecond)
		return nil
	})
	if err := h.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	j := h.Job()
	if j.Timings.Run <= 0 || j.Timings.Wait <= 0 {
		t.Fatalf("timings = %+v", j.Timings)
	}
	if len(q.Snapshot()) != 1 || q.Snapshot()[0].ID != j.ID {
		t.Fatalf("snapshot = %+v", q.Snapshot())
	}
}

func TestSubmitAfterCloseFails(t *testing.T) {
	q := New(nil)
	q.Close()
	h := q.Submit(Request{Kind: KindTTS}, func(context.Context) error { return nil })
	if err := h.Wait(context.Background()); err == nil {
		t.Fatal("submit after close must fail")
	}
}
