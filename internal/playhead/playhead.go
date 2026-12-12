// Package playhead 实现时间轴播放头的显示插值（方案 §11.3）。
//
// 播放头只是显示，不是同步时钟：它永远不驱动音频 Seek，也不参与音画纠偏。
// 系统视频播放器约每 250ms 推一次位置信号，直接用它画播放头会跳帧；
// 这里在两次采样之间用单调时钟按播放速率外推，并在时钟失联时停住。
package playhead

import (
	"sync"
	"time"
)

// Tracker 记录最近一次播放器位置采样，并在帧刷新时给出插值位置。
type Tracker struct {
	mu         sync.Mutex
	maxSilence time.Duration
	anchorNS   int64
	anchoredAt time.Time
	rate       float64
	hasAnchor  bool
	lost       bool
}

// New 创建插值器。maxSilence <= 0 时使用 250ms（beta.12 的采样周期）。
func New(maxSilence time.Duration) *Tracker {
	if maxSilence <= 0 {
		maxSilence = 250 * time.Millisecond
	}
	return &Tracker{maxSilence: maxSilence, rate: 1}
}

// Observe 收到播放器的位置采样后重新锚定。rate <= 0 时按 1 处理。
func (t *Tracker) Observe(positionNS int64, rate float64, now time.Time) {
	if rate <= 0 {
		rate = 1
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.anchorNS = positionNS
	t.anchoredAt = now
	t.rate = rate
	t.hasAnchor = true
	t.lost = false
}

// Reset 在暂停、Seek、结束或切换项目时立即用真实位置覆盖插值。
func (t *Tracker) Reset(positionNS int64, now time.Time) {
	t.Observe(positionNS, 1, now)
}

// At 返回当前显示位置（纳秒）。第二个返回值表示是否处于有效外推状态：
// 无采样、超过一个采样周期未收到新采样时为 false，此时返回最后锚点。
func (t *Tracker) At(now time.Time) (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hasAnchor {
		return 0, false
	}
	elapsed := now.Sub(t.anchoredAt)
	if elapsed < 0 {
		// 单调时钟倒退：不外推。
		return t.anchorNS, false
	}
	if elapsed > t.maxSilence {
		t.lost = true
		return t.anchorNS, false
	}
	return t.anchorNS + int64(float64(elapsed)*t.rate), true
}

// Lost 报告上一次 At 是否判定为时钟失联。UI 可据此提示"位置未更新"。
func (t *Tracker) Lost() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lost
}
