package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ModelGate 串行化模型换入换出（方案 §15.1）。
//
// 它不启动引擎进程，也不假装能释放显存：换出由调用方提供的 evict 回调执行。
// 换入失败时保持原模型状态不变，并返回真实错误，相关任务由调用方标记失败。
type ModelGate struct {
	mu      sync.Mutex
	current string
	usage   map[string]int64
	lastUse map[string]time.Time
	budget  int64
	load    func(context.Context, string) error
	evict   func(context.Context, string) error
}

// NewModelGate 创建模型门闩。budget <= 0 表示不限制；load/evict 可为 nil。
func NewModelGate(budget int64, load, evict func(context.Context, string) error) *ModelGate {
	return &ModelGate{
		usage:   map[string]int64{},
		lastUse: map[string]time.Time{},
		budget:  budget,
		load:    load,
		evict:   evict,
	}
}

// Ensure 保证 id 是当前加载的模型，返回换入耗时（已加载时为 0）。
// bytes 是该模型的常驻显存估计，超出预算时拒绝换入。
func (g *ModelGate) Ensure(ctx context.Context, id string, bytes int64) (time.Duration, error) {
	if id == "" {
		return 0, errors.New("模型 ID 为空")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current == id {
		g.lastUse[id] = time.Now()
		return 0, nil
	}
	if bytes < 0 {
		bytes = 0
	}
	if g.budget > 0 && bytes > g.budget {
		return 0, fmt.Errorf("模型 %s 估计显存 %d 超出预算 %d", id, bytes, g.budget)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	start := time.Now()
	if g.current != "" && g.evict != nil {
		if err := g.evict(ctx, g.current); err != nil {
			return 0, fmt.Errorf("换出模型 %s 失败：%w", g.current, err)
		}
		delete(g.usage, g.current)
	}
	if g.load != nil {
		if err := g.load(ctx, id); err != nil {
			return 0, fmt.Errorf("换入模型 %s 失败：%w", id, err)
		}
	}
	g.current = id
	g.usage[id] = bytes
	g.lastUse[id] = time.Now()
	return time.Since(start), nil
}

// Current 返回当前加载的模型 ID。
func (g *ModelGate) Current() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.current
}

// Usage 返回当前模型的显存估计。
func (g *ModelGate) Usage() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.usage[g.current]
}

// Drop 清空当前模型记录；引擎重启后调用，确保下次任务重新换入。
func (g *ModelGate) Drop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.current = ""
	g.usage = map[string]int64{}
	g.lastUse = map[string]time.Time{}
}
