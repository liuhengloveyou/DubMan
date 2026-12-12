package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"DubMan/internal/engine"
)

func TestModelGateSerializesLoads(t *testing.T) {
	var mu sync.Mutex
	loads := 0
	active := 0
	maxActive := 0
	g := NewModelGate(0, func(_ context.Context, id string) error {
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		loads++
		active--
		mu.Unlock()
		return nil
	}, nil)

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.Ensure(context.Background(), "tts", 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if loads != 1 || maxActive != 1 {
		t.Fatalf("loads = %d, max concurrent = %d, want 1/1", loads, maxActive)
	}
	if g.Current() != "tts" {
		t.Fatalf("current = %q", g.Current())
	}
}

func TestModelGateSwitchEvicts(t *testing.T) {
	var evicted []string
	var loaded []string
	g := NewModelGate(100, func(_ context.Context, id string) error {
		loaded = append(loaded, id)
		return nil
	}, func(_ context.Context, id string) error {
		evicted = append(evicted, id)
		return nil
	})
	if _, err := g.Ensure(context.Background(), "tts", 60); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Ensure(context.Background(), "vc", 40); err != nil {
		t.Fatal(err)
	}
	if len(evicted) != 1 || evicted[0] != "tts" {
		t.Fatalf("evicted = %v", evicted)
	}
	if g.Current() != "vc" || g.Usage() != 40 {
		t.Fatalf("current=%s usage=%d", g.Current(), g.Usage())
	}
	// 显存预算不足时不切模型，也不写状态。
	if _, err := g.Ensure(context.Background(), "asr", 101); err == nil {
		t.Fatal("over-budget model must be rejected")
	}
	if g.Current() != "vc" {
		t.Fatal("failed switch must not change current model")
	}
}

func TestModelGateLoadFailureKeepsState(t *testing.T) {
	boom := errors.New("load failed")
	g := NewModelGate(0, func(_ context.Context, id string) error {
		if id == "vc" {
			return boom
		}
		return nil
	}, nil)
	if _, err := g.Ensure(context.Background(), "tts", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Ensure(context.Background(), "vc", 0); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if g.Current() != "tts" {
		t.Fatalf("failed load changed current to %q", g.Current())
	}
	g.Drop()
	if g.Current() != "" {
		t.Fatal("Drop must clear current model")
	}
}

// fakeEngine 只实现模型调用，其余方法由 nil 接口嵌入满足（不会被调用）。
type fakeEngine struct {
	engine.Service
	mu       sync.Mutex
	calls    []string
	priority []Priority
}

func (f *fakeEngine) Synthesize(ctx context.Context, _ engine.Synthesis) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "tts")
	f.mu.Unlock()
	return []byte("wav"), ctx.Err()
}

func (f *fakeEngine) Convert(ctx context.Context, _ engine.Conversion) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "vc")
	f.mu.Unlock()
	return nil, ctx.Err()
}

func (f *fakeEngine) Transcribe(ctx context.Context, _ engine.Transcription) (engine.Transcript, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "asr")
	f.mu.Unlock()
	return engine.Transcript{}, ctx.Err()
}

func TestRunnerRoutesThroughQueue(t *testing.T) {
	fe := &fakeEngine{}
	q := New(map[Kind]int{KindTTS: 1, KindVC: 1, KindASR: 1})
	r := NewRunner(q, fe, nil)
	data, err := r.Synthesize(context.Background(), engine.Synthesis{}, RunOptions{Priority: PriorityForeground})
	if err != nil || string(data) != "wav" {
		t.Fatalf("synth = %q err=%v", data, err)
	}
	if _, err := r.Convert(context.Background(), engine.Conversion{}, RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Transcribe(context.Background(), engine.Transcription{}, RunOptions{}); err != nil {
		t.Fatal(err)
	}
	fe.mu.Lock()
	defer fe.mu.Unlock()
	if len(fe.calls) != 3 || fe.calls[0] != "tts" || fe.calls[1] != "vc" || fe.calls[2] != "asr" {
		t.Fatalf("calls = %v", fe.calls)
	}
	if len(q.Snapshot()) != 3 {
		t.Fatalf("history = %d, want 3", len(q.Snapshot()))
	}
}
