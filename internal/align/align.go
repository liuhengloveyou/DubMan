// Package align 实现逐句配音的语速跟随（方案 §7.4）。
//
// 克隆出来的每句配音，播放速度应当与原片该句一致。原片每句语速都不同，
// 所以速率必须逐句计算——不存在“全局语速参数”这种东西。
//
// 处理顺序，命中即停：
//
//	L0 原速      语音明显短于原片区间 → 原速放置，句尾留白（不为了填满而放慢）
//	L1 跟随语速  保音高变速，使语音恰好填满原片该句的区间（rate 逐句计算）
//	L2 占用停顿  区间内放不下（超出变速上限）→ 占满到下一句起点之前
//	L3 仍然越界  连句间停顿都占满仍放不下 → 顶到变速上限、保留完整语音并标记 overflow
//
// 硬性约束：
//   - 绝不截断语音：裁剪只发生在素材首尾的纯静音上，并且保留安全边距；
//   - 绝不与下一句重叠：可占用区间由调用方给出（下一句起点 − 保护间隔）；
//   - 绝不用线性重采样冒充变速：变速一律由混音层的 atempo（保音高）完成。
//
// 本包保持纯粹：不做文件 I/O、不依赖 UI。静音谷检测接受 PCM 样本，
// 由调用方负责解码。
package align

import "math"

// Options 是对齐的可配置阈值；零值字段使用默认值。
type Options struct {
	// Enabled 为 false 时不做任何处理（“保持原始韵律”）：不裁剪、不变速，
	// 只如实报告是否会与下一句重叠。
	Enabled bool
	// MaxRate 是保音高变速上限，默认 2.0。超过它音质劣化明显，
	// 因此宁可占用句间停顿（L2）也不越过这个上限。
	MaxRate float64
	// MinRate 是变速下限，默认 0.5。
	MinRate float64
	// SlowdownFloor 决定“语音偏短时要不要放慢填满区间”：
	// 语音时长 ≥ 区间 × SlowdownFloor 时轻微放慢填满（L1），
	// 否则原速播放留白（L0）。默认 0.9，即最多放慢 10%。
	SlowdownFloor float64
	// TrimGuardNS 是裁剪首尾静音时保留的安全边距，默认 30ms。
	// 静音谷的边界紧贴语音起音，直接裁到边界会切掉轻辅音。
	TrimGuardNS int64
}

const (
	maxTrimPerEdgeNS     = int64(150_000_000)
	maxTotalTrimFraction = 0.20
	defaultMaxRate       = 2.0
	defaultMinRate       = 0.5
	defaultSlowdownFloor = 0.9
	defaultTrimGuardNS   = int64(30_000_000)
)

func (o Options) withDefaults() Options {
	if o.MaxRate <= 0 || o.MaxRate > 100 {
		o.MaxRate = defaultMaxRate
	}
	if o.MinRate <= 0 || o.MinRate >= 1 {
		o.MinRate = defaultMinRate
	}
	if o.MinRate > o.MaxRate {
		o.MinRate = o.MaxRate
	}
	if o.SlowdownFloor <= 0 || o.SlowdownFloor > 1 {
		o.SlowdownFloor = defaultSlowdownFloor
	}
	if o.TrimGuardNS < 0 {
		o.TrimGuardNS = defaultTrimGuardNS
	}
	if o.TrimGuardNS == 0 {
		o.TrimGuardNS = defaultTrimGuardNS
	}
	return o
}

// Result 是一次对齐的结论；Result 同时可持久化为 model.AlignmentRecord。
type Result struct {
	Level            string  // L0 / L1 / L2 / L3
	Rate             float64 // 实际播放速度；L0 为 1
	TrimInNS         int64   // 从素材头部裁掉的静音（推进 SourceIn）
	TrimOutNS        int64   // 从素材尾部裁掉的静音（收缩 SourceOut）
	SourceDurationNS int64   // 对齐前的原始音频时长
	SpeechDurationNS int64   // 裁掉首尾静音后的语音时长（素材时间域）
	ResultDurationNS int64   // 对齐后 Clip 在时间轴上的播放时长
	SpillNS          int64   // 越过原片该句区间、占用句间停顿的时长；>0 即 L2
	OverflowNS       int64   // 越过可占用区间、会与下一句重叠的部分；>0 即 L3
}

// Target 是原始台词的区间约束（来自 ASR 或人工确认，不可修改）。
type Target struct {
	StartNS int64
	EndNS   int64 // EndNS <= StartNS 视为无效目标（无可靠台词时间）
	// LimitNS 是本句允许占用的最晚结束时间（下一句起点 − 保护间隔，
	// 且不超过节目末尾）。> StartNS 时它就是硬上限：片段结束时间不得越过它。
	// 留 0 表示没有句间停顿可占用，只能待在 [StartNS, EndNS) 内。
	LimitNS int64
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
//     Clip.StartNS 保持语音起点对齐台词起点；
//   - SpillNS > 0 表示片段越过原片该句的结束时间，占用了句间停顿；
//   - OverflowNS > 0 表示连句间停顿都占满仍放不下，会与下一句重叠。
//
// 目标区间无效（无台词时间）时返回 L0 原样放置。
func Align(sourceDurNS int64, target Target, valleys []Valley, opts Options) Result {
	opts = opts.withDefaults()
	res := Result{
		Level: "L0", Rate: 1,
		SourceDurationNS: sourceDurNS, SpeechDurationNS: sourceDurNS,
		ResultDurationNS: sourceDurNS,
	}
	if sourceDurNS <= 0 {
		return res
	}
	window := target.EndNS - target.StartNS
	if window <= 0 || target.StartNS < 0 {
		// 没有可靠台词时间：原样放置，不做任何处理。
		return res
	}
	// 可占用区间：原片该句区间，必要时可以延伸到下一句起点之前。
	avail := window
	if target.LimitNS > target.StartNS {
		avail = target.LimitNS - target.StartNS
	}

	if !opts.Enabled {
		// “保持原始韵律”：不裁剪、不变速，只如实报告是否会重叠。
		res.ResultDurationNS = sourceDurNS
		if sourceDurNS > avail {
			res.Level = "L3"
			res.OverflowNS = sourceDurNS - avail
		}
		return res
	}

	// 1) 裁掉素材首尾的纯静音。裁剪发生在源时间域，不影响语速。
	head, tail := headTailValleys(valleys, sourceDurNS)
	trimHead := min64(trimmable(head, opts.TrimGuardNS), maxTrimPerEdgeNS)
	trimTail := min64(trimmable(tail, opts.TrimGuardNS), maxTrimPerEdgeNS)
	// 能量阈值只能提供“疑似静音”证据，不能证明其中没有轻辅音、气声或尾音。
	// 因此首尾各自最多裁 150ms，累计最多裁素材的 20%；超出的部分保留，
	// 宁可留一点静音，也不能为了时间轴对齐破坏原始语音内容。
	maxTotalTrim := int64(float64(sourceDurNS) * maxTotalTrimFraction)
	if trimHead+trimTail > maxTotalTrim {
		if maxTotalTrim <= 0 {
			trimHead, trimTail = 0, 0
		} else {
			headShare := int64(math.Round(float64(maxTotalTrim) * float64(trimHead) / float64(trimHead+trimTail)))
			trimHead = headShare
			trimTail = maxTotalTrim - headShare
		}
	}
	if trimHead+trimTail >= sourceDurNS {
		// 整段都是静音：没有任何可保留的语音，不裁剪。
		trimHead, trimTail = 0, 0
	}
	speech := sourceDurNS - trimHead - trimTail
	res.TrimInNS, res.TrimOutNS = trimHead, trimTail
	res.SpeechDurationNS = speech

	// 2) 逐句计算语速：让语音恰好填满原片该句的区间。
	//
	// 拟合目标通常是原片该句区间；只有当下一句起点比本句结束还早
	// （原片两句本身重叠）时，目标才收紧到可占用区间。
	fitDur := window
	if avail < fitDur {
		fitDur = avail
	}
	rate := 1.0
	level := "L0"
	switch {
	case speech <= fitDur:
		// 语音偏短：只有轻微放慢才填满区间；差得多就原速播放、句尾留白，
		// 刻意把语速拖慢到原片以下听感更差。
		if float64(speech) >= float64(fitDur)*opts.SlowdownFloor {
			rate = float64(speech) / float64(fitDur)
			level = "L1"
		}
	case float64(speech)/float64(fitDur) <= opts.MaxRate:
		// 语音偏长但在变速上限内：按原片该句的语速放快。
		rate = float64(speech) / float64(fitDur)
		level = "L1"
	case speech <= avail:
		// 区间内放不下，但原速就能放进句间停顿：不再变速。
		rate = 1
		level = "L2"
	case float64(speech)/float64(avail) <= opts.MaxRate:
		// 占用句间停顿后可以在变速上限内放下。
		rate = float64(speech) / float64(avail)
		level = "L2"
	default:
		// 连句间停顿都占满仍放不下：顶到变速上限，保留完整语音，
		// 越界部分如实标记，由用户决定精简文案还是重新生成。
		rate = opts.MaxRate
		level = "L3"
	}
	if rate < opts.MinRate {
		rate = opts.MinRate
	}
	if rate > opts.MaxRate {
		rate = opts.MaxRate
	}

	played := int64(math.Round(float64(speech) / rate))
	if played < 0 {
		played = 0
	}
	res.Level = level
	res.Rate = rate
	res.ResultDurationNS = played
	if played > window {
		res.SpillNS = played - window
	}
	if played > avail {
		res.OverflowNS = played - avail
		res.Level = "L3"
	}
	return res
}

// min64 返回两个非负时长中的较小值。
func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// trimmable 返回一个首尾静音谷里可以安全裁掉的时长：
// 整段静音减去安全边距，边距用来保护紧贴谷边界的语音起音/收音。
func trimmable(v Valley, guardNS int64) int64 {
	d := v.Duration() - guardNS
	if d < 0 {
		return 0
	}
	return d
}

// headTailValleys 返回素材真正首尾的静音谷（若存在）。
// 只允许处理首尾静音；句中停顿无法在单区间 Clip 模型内裁剪。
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

// DetectValleys 用能量阈值检测静音谷（方案要求来自能量/VAD 检测，
// 不允许按固定间隔猜测）。samples 是单声道 PCM；nsPerSample 把采样索引
// 换算成纳秒位置。
//
// 判定：连续 silentFrames 个样本的绝对值都低于 threshold 视为静音。
// 返回的谷按时间顺序排列，首尾的谷即可裁剪的候选。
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
