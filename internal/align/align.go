// Package align 实现逐句配音的自动时长对齐（方案 §7.4）。
//
// 对齐在“生成完成 → 进入时间轴”之间执行：把生成的句子贴合回原片节奏，
// 不修改台词的原始识别时间，保留原始素材作为可回退版本。
//
// 分级策略，按顺序尝试，命中即停：
//
//	L0 精确      时长差 ≤ 3% 或 ≤ 80ms            原速放置
//	L1 保音高变速 时长差在 ±MaxRateDelta（默认12%）内  atempo 适配
//	L2 停顿再分配 只在首尾静音谷裁剪静音（单次 ≤150ms，累计 ≤ 原时长 20%）
//	L3 越界      不截断、不再变速，标记 overflow
//
// 本包保持纯粹：不做文件 I/O、不依赖 UI。静音谷检测接受 PCM 样本，
// 由调用方负责解码。
package align

import "math"

// Options 是对齐的可配置阈值；零值字段使用默认值。
type Options struct {
	// Enabled 为 false 时只做 L0 判定（“保持原始韵律”）。
	Enabled bool
	// MaxRateDelta 是 L1 允许的变速幅度，默认 0.12（±12%）。
	MaxRateDelta float64
	// MaxSinglePauseNS 是 L2 单个静音谷允许裁剪的上限，默认 150ms。
	MaxSinglePauseNS int64
	// MaxTotalPauseRatio 是 L2 累计裁剪量相对原时长的上限，默认 0.20。
	MaxTotalPauseRatio float64
	// L0 命中的时长差上限：3% 或 80ms，取较大者。
	L0Ratio      float64
	L0AbsoluteNS int64
}

const (
	defaultMaxRateDelta      = 0.12
	defaultMaxSinglePauseNS  = int64(150_000_000)
	defaultMaxTotalPauseRisk = 0.20
	defaultL0Ratio           = 0.03
	defaultL0AbsoluteNS      = int64(80_000_000)
)

func (o Options) withDefaults() Options {
	if o.MaxRateDelta <= 0 || o.MaxRateDelta >= 1 {
		o.MaxRateDelta = defaultMaxRateDelta
	}
	if o.MaxSinglePauseNS <= 0 {
		o.MaxSinglePauseNS = defaultMaxSinglePauseNS
	}
	if o.MaxTotalPauseRatio <= 0 || o.MaxTotalPauseRatio >= 1 {
		o.MaxTotalPauseRatio = defaultMaxTotalPauseRisk
	}
	if o.L0Ratio <= 0 {
		o.L0Ratio = defaultL0Ratio
	}
	if o.L0AbsoluteNS <= 0 {
		o.L0AbsoluteNS = defaultL0AbsoluteNS
	}
	return o
}

// Result 是一次对齐的结论；Result 同时可持久化为 model.AlignmentRecord。
type Result struct {
	Level            string  // L0 / L1 / L2 / L3
	Rate             float64 // L1/L2 命中后的播放速度；其他级别为 1
	TrimInNS         int64   // L2 从素材头部裁掉的静音（推进 SourceIn）
	TrimOutNS        int64   // L2 从素材尾部裁掉的静音（收缩 SourceOut）
	SourceDurationNS int64   // 对齐前的原始音频时长
	ResultDurationNS int64   // 对齐后 Clip 的播放时长
	OverflowNS       int64   // 超出台词区间的部分；>0 即 L3
}

// Target 是原始台词的区间约束（来自 ASR 或人工确认，不可修改）。
type Target struct {
	StartNS int64
	EndNS   int64 // EndNS <= StartNS 视为无效目标（无可靠台词时间）
}

// Valley 是素材内部的一段静音（能量谷）。Inclusive of [InNS, OutNS)。
type Valley struct {
	InNS  int64
	OutNS int64
}

// Duration 返回静音谷时长。
func (v Valley) Duration() int64 { return v.OutNS - v.InNS }

// Align 计算一条生成音频（时长 sourceDurNS）相对台词区间 target 的对齐方案。
//
// 返回的 Result 描述了如何摆放 Clip：
//   - Rate 写入 Clip.PlaybackRate；
//   - TrimInNS / TrimOutNS 分别推进 Clip.SourceInNS、收缩 Clip.SourceOutNS，
//     同时 Clip.StartNS 保持语音起点对齐台词起点；
//   - OverflowNS > 0 时保留完整音频（L3），由 UI 提示用户决策。
//
// 目标区间无效（无台词时间）时返回 L0 原样放置。
func Align(sourceDurNS int64, target Target, valleys []Valley, opts Options) Result {
	opts = opts.withDefaults()
	res := Result{Level: "L0", Rate: 1, SourceDurationNS: sourceDurNS, ResultDurationNS: sourceDurNS}
	if sourceDurNS <= 0 {
		return res
	}
	if target.EndNS <= target.StartNS || target.StartNS < 0 {
		// 没有可靠台词时间：原样放置，不做任何处理。
		return res
	}
	targetDur := target.EndNS - target.StartNS
	diff := sourceDurNS - targetDur // 正 = 音频偏长，负 = 偏短
	absDiff := diff
	if absDiff < 0 {
		absDiff = -absDiff
	}
	l0Limit := int64(float64(targetDur) * opts.L0Ratio)
	if opts.L0AbsoluteNS > l0Limit {
		l0Limit = opts.L0AbsoluteNS
	}
	if absDiff <= l0Limit {
		return res // L0 精确命中
	}
	if !opts.Enabled {
		// “保持原始韵律”：不做 L1–L3，原样放置并如实报告越界。
		if diff > 0 {
			res.OverflowNS = diff
			res.Level = "L3"
		}
		return res
	}
	// L1：保音高变速。rate = 源时长 / 目标时长，>1 表示要放快。
	rate := float64(sourceDurNS) / float64(targetDur)
	if rate >= 1-opts.MaxRateDelta && rate <= 1+opts.MaxRateDelta {
		res.Level = "L1"
		res.Rate = rate
		res.ResultDurationNS = targetDur
		return res
	}
	// L1 到边界仍不够：把速率钳到边界，剩余差异交给 L2。
	if rate > 1+opts.MaxRateDelta {
		rate = 1 + opts.MaxRateDelta
	} else if rate < 1-opts.MaxRateDelta {
		rate = 1 - opts.MaxRateDelta
	}
	// 速率钳到边界后，音频播放时长：
	playedDur := int64(math.Round(float64(sourceDurNS) / rate))
	remaining := playedDur - targetDur // 正 = 还超时，需要 L2 裁静音
	if remaining <= 0 {
		// 变速已足够（音频偏短场景下钳边界的速率让播放时长 ≤ 目标）。
		res.Level = "L1"
		res.Rate = rate
		res.ResultDurationNS = playedDur
		if -remaining > 0 {
			// 仍在目标内留白，不属于越界。
			res.OverflowNS = 0
		}
		return res
	}
	// L2：只裁首尾静音谷，不动有声段。
	//
	// 注意时间域：remaining 是播放时间（已施加 rate），而静音谷与裁剪量
	// 都在源素材时间域（Clip.SourceIn/SourceOut）。裁剪需求必须先乘 rate
	// 换算回源时间，否则变速后会把语音一起裁掉，或漏裁导致仍然越界。
	totalLimit := int64(float64(sourceDurNS) * opts.MaxTotalPauseRatio)
	head, tail := headTailValleys(valleys, sourceDurNS)
	needSource := int64(math.Round(float64(remaining) * rate))
	trimHead := clampTrim(head, needSource, opts.MaxSinglePauseNS, totalLimit)
	trimTail := clampTrim(tail, needSource-trimHead, opts.MaxSinglePauseNS, totalLimit-trimHead)
	// 用裁剪后的源区间重新计算播放时长，而不是把源时间直接从播放时间里减。
	res.ResultDurationNS = int64(math.Round(float64(sourceDurNS-trimHead-trimTail) / rate))
	if res.ResultDurationNS <= targetDur {
		res.Level = "L2"
		res.Rate = rate
		res.TrimInNS = trimHead
		res.TrimOutNS = trimTail
		return res
	}
	// L3：裁静音也不够。不截断、不再变速，保留完整音频标记越界。
	res.Level = "L3"
	res.Rate = 1 // 回到原速，保证韵律完全不被改变
	res.TrimInNS = 0
	res.TrimOutNS = 0
	res.ResultDurationNS = sourceDurNS
	res.OverflowNS = sourceDurNS - targetDur
	return res
}

// headTailValleys 返回素材真正首尾的静音谷（若存在）。
// L2 只允许处理首尾静音；句中静音无法在单区间 Clip 模型内裁剪。
// 头部谷必须覆盖素材起点；尾部谷必须延伸到素材末尾——否则裁剪会切掉语音。
// 采样点换算会有纳秒级误差，末尾判定留 1ms 容差。
func headTailValleys(valleys []Valley, sourceDurNS int64) (head, tail Valley) {
	const tailToleranceNS = int64(1_000_000)
	tailFound := false
	for _, v := range valleys {
		if v.Duration() <= 0 {
			continue
		}
		if v.InNS <= 0 && v.OutNS > head.OutNS {
			head = v
		}
		// 多个谷都触及末尾时，取最靠后的那个，尽量少裁。
		if v.OutNS >= sourceDurNS-tailToleranceNS && (!tailFound || v.InNS > tail.InNS) {
			tail = v
			tailFound = true
		}
	}
	return head, tail
}

// clampTrim 在多个上限内取可裁剪量。
func clampTrim(v Valley, need, singleLimit, totalLimit int64) int64 {
	if need <= 0 || v.Duration() <= 0 {
		return 0
	}
	avail := v.Duration()
	if singleLimit < avail {
		avail = singleLimit
	}
	if totalLimit < avail {
		avail = totalLimit
	}
	if avail > need {
		avail = need
	}
	if avail < 0 {
		return 0
	}
	return avail
}

// DetectValleys 用能量阈值检测静音谷（方案要求来自能量/VAD 检测，
// 不允许按固定间隔猜测）。samples 是单声道 PCM；nsPerSample 把采样索引
// 换算成纳秒位置。
//
// 判定：连续 silentFrames 个样本的绝对值都低于 threshold 视为静音。
// 返回的谷按时间顺序排列，首尾的谷即 L2 可裁剪的候选。
func DetectValleys(samples []float32, threshold float32, silentFrames int, nsPerSample int64) []Valley {
	if len(samples) == 0 || silentFrames <= 0 || nsPerSample <= 0 {
		return nil
	}
	var out []Valley
	runStart := -1
	for i, s := range samples {
		if absf(s) < threshold {
			if runStart < 0 {
				runStart = i
			}
			continue
		}
		if runStart >= 0 && i-runStart >= silentFrames {
			out = append(out, Valley{
				InNS:  int64(runStart) * nsPerSample,
				OutNS: int64(i) * nsPerSample,
			})
		}
		runStart = -1
	}
	if runStart >= 0 && len(samples)-runStart >= silentFrames {
		out = append(out, Valley{
			InNS:  int64(runStart) * nsPerSample,
			OutNS: int64(len(samples)) * nsPerSample,
		})
	}
	return out
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
