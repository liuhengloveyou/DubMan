// Package align 实现逐句配音的语速跟随（方案 §7.4/§F4/§G5：自然度优先，
// 不把「填满原声窗口」作为目标）。
//
// 克隆出来的每句配音，播放速度应当与原片该句接近。原片每句语速都不同，
// 所以速率必须逐句计算——不存在“全局语速参数”这种东西。
//
// 处理顺序，命中即停：
//
//	L0 原速留白  与台词区间相差 ≤ max(区间×3%, 80ms)，或偏短超出变速下限
//	            → 原速播放，句尾留白；绝不为了填满区间而刻意拖慢
//	L1 带内变速  语速差在 ±12% 保音高变速带内 → 恰好适配台词区间
//	L2 钳界修剪  超出变速带 → 钳到带上限，再裁掉首尾有界纯静音补差
//	            （单边 ≤150ms、合计 ≤20% 素材、保留 30ms 安全边距）
//	L2F 强制适配  仍放不下 → 允许占用句间停顿（LimitNS 之内），并用更宽
//	            但仍有硬上限（HardMaxRate，默认 1.5x）的保音高变速，把
//	            完整语音放进可用区间。这是「不重叠也不截断」的兜底级。
//	L3 完整保留  连强制适配都放不下 → 回到原速、保留完整语音并报告
//	            overflow；绝不变速截断，由用户决定重写文案或重新生成
//
// 硬性约束：
//   - L3 绝不变速、绝不裁剪：完整语音是最高优先级；
//   - 裁剪只发生在素材首尾的纯静音上，且受多重上限约束，宁可留静音也不丢语音；
//   - 变速一律由混音层的 atempo（保音高）完成，不用线性重采样冒充；
//   - 下一句起点与视频末尾是冲突参考（Target.LimitNS），不是拟合目标，
//     更不是裁剪边界（方案 §5.8）。
//
// 本包保持纯粹：不做文件 I/O、不依赖 UI。静音谷检测接受 PCM 样本，
// 由调用方负责解码。
package align

import "math"

// Options 是对齐的可配置阈值；零值字段使用默认值。
type Options struct {
	// Enabled 为 false 时不做任何处理（“保持原始韵律”）：不裁剪、不变速，
	// 只如实报告是否会与台词区间冲突。
	Enabled bool
	// MaxRate 是保音高变速带上限，默认 1.12（方案 §F4：语速变化超过
	// ±12% 听感明显劣化，宁可留白或报告冲突也不强行适配）。
	MaxRate float64
	// MinRate 是变速带下限，默认 0.88。短于此比例的语音保持原速留白。
	MinRate float64
	// TrimGuardNS 是裁剪首尾静音时保留的安全边距，默认 30ms。
	// 静音谷的边界紧贴语音起音，直接裁到边界会切掉轻辅音。
	TrimGuardNS int64
	// HardMaxRate 是强制适配级（L2F）允许的保音高变速硬上限，默认 2.0，
	// 与混音层 atempo 的实际上限一致：不重叠、不截断的优先级高于语速自然度，
	// 超过 2x 才允许报告冲突。
	HardMaxRate float64
}

const (
	// l0ToleranceRel / l0ToleranceAbs 定义 L0 的“听感无差”容差：
	// 相对区间 3% 或绝对 80ms，取较大者。保证极短句不会被过度变速。
	l0ToleranceRel   = 0.03
	l0ToleranceAbsNS = int64(80_000_000)

	// minForcedWindowNS 是强制适配级（L2F）的最小台词窗口。窗口比这更短的
	// 极短句宁可报告冲突也不大幅变速——与 L0 的 80ms 绝对容差同一保护意图。
	minForcedWindowNS = int64(500_000_000)

	maxTrimPerEdgeNS     = int64(150_000_000)
	maxTotalTrimFraction = 0.20

	defaultMaxRate     = 1.12
	defaultMinRate     = 0.88
	defaultTrimGuardNS = int64(30_000_000)
	defaultHardMaxRate = 2.0
)

func (o Options) withDefaults() Options {
	if o.MaxRate <= 1 || o.MaxRate > 100 {
		o.MaxRate = defaultMaxRate
	}
	if o.MinRate <= 0 || o.MinRate >= 1 {
		o.MinRate = defaultMinRate
	}
	if o.MinRate > o.MaxRate {
		o.MinRate = o.MaxRate
	}
	if o.TrimGuardNS <= 0 {
		o.TrimGuardNS = defaultTrimGuardNS
	}
	if o.HardMaxRate <= o.MaxRate || o.HardMaxRate > 4 {
		o.HardMaxRate = defaultHardMaxRate
	}
	if o.HardMaxRate < o.MaxRate {
		o.HardMaxRate = o.MaxRate
	}
	return o
}

// Result 是一次对齐的结论；Result 同时可持久化为 model.AlignmentRecord。
type Result struct {
	Level            string  // L0 / L1 / L2 / L3
	Rate             float64 // 实际播放速度；L0/L3 恒为 1
	TrimInNS         int64   // 从素材头部裁掉的静音（推进 SourceIn）；仅 L2 非零
	TrimOutNS        int64   // 从素材尾部裁掉的静音（收缩 SourceOut）；仅 L2 非零
	SourceDurationNS int64   // 对齐前的原始音频时长
	SpeechDurationNS int64   // 参与播放的语音时长（素材时间域）
	ResultDurationNS int64   // 对齐后 Clip 在时间轴上的播放时长
	SpillNS          int64   // 播放结束越过台词区间结束时间的部分（信息性）
	OverflowNS       int64   // L3 冲突：完整语音越过台词区间的部分；>0 即与后文冲突
}

// Target 是原始台词的区间约束（来自 ASR 或人工确认，不可修改）。
type Target struct {
	StartNS int64
	EndNS   int64 // EndNS <= StartNS 视为无效目标（无可靠台词时间）
	// LimitNS 是冲突参考边界（下一句起点 − 保护间隔，或视频末尾），
	// 仅作为记录与 UI 展示（方案 §5.8：布局建议，不是拟合目标，
	// 也不是裁剪边界）。对齐算法不使用它收敛结果。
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
//   - TrimInNS / TrimOutNS 仅在 L2 非零，分别推进 Clip.SourceInNS、收缩
//     Clip.SourceOutNS，Clip.StartNS 保持语音起点对齐台词起点；
//   - L3 时 Rate 恒为 1、无裁剪，完整语音的越界部分记录在 OverflowNS。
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

	if !opts.Enabled {
		// “保持原始韵律”：不裁剪、不变速，只如实报告是否会冲突。
		if sourceDurNS > window {
			res.Level = "L3"
			res.OverflowNS = sourceDurNS - window
		}
		return res
	}

	// L0：与台词区间的差在「听感无差」容差内（相对 3% 或绝对 80ms），
	// 原速播放。哪怕略超出区间也保持原速——几十毫秒的差异不该用变速
	// 去抹平（方案 §F4：自然度优先）。
	tolerance := int64(float64(window) * l0ToleranceRel)
	if tolerance < l0ToleranceAbsNS {
		tolerance = l0ToleranceAbsNS
	}
	diff := sourceDurNS - window
	if diff < 0 {
		diff = -diff
	}
	if diff <= tolerance {
		res.ResultDurationNS = sourceDurNS
		if sourceDurNS > window {
			res.SpillNS = sourceDurNS - window
		}
		return res
	}

	ratio := float64(sourceDurNS) / float64(window)
	if ratio < opts.MinRate {
		// 偏短超出变速带：原速留白，不刻意拖慢填满区间。
		res.ResultDurationNS = sourceDurNS
		return res
	}
	if ratio <= opts.MaxRate {
		// L1：带内保音高变速，恰好适配台词区间。
		res.Level = "L1"
		res.Rate = ratio
		res.ResultDurationNS = window
		return res
	}

	// 超出变速带：先钳到带上限看能不能放下。
	rate := opts.MaxRate
	played := float64(sourceDurNS) / rate
	excess := played - float64(window)
	// 需要从素材里裁掉的静音量（源时间域：裁剪在变速之前生效）。
	trimNeeded := int64(math.Round(excess * rate))
	head, tail := headTailValleys(valleys, sourceDurNS)
	availHead := min64(trimmable(head, opts.TrimGuardNS), maxTrimPerEdgeNS)
	availTail := min64(trimmable(tail, opts.TrimGuardNS), maxTrimPerEdgeNS)
	// 能量阈值只能提供「疑似静音」证据，不能证明其中没有轻辅音、气声或
	// 尾音，因此裁剪受三重约束：单边 150ms、合计 20% 素材、30ms 安全边距。
	maxTotalTrim := int64(float64(sourceDurNS) * maxTotalTrimFraction)
	if maxTotalTrim < availHead+availTail {
		if maxTotalTrim <= 0 {
			availHead, availTail = 0, 0
		} else {
			headShare := int64(math.Round(float64(maxTotalTrim) * float64(availHead) / float64(availHead+availTail)))
			availHead = headShare
			availTail = maxTotalTrim - headShare
		}
	}
	if trimNeeded <= availHead+availTail && availHead+availTail > 0 {
		// L2：钳界速率 + 有界静音修剪，恰好放下完整语音。
		// 头部静音离语音更远、误切风险更低，优先使用头部配额。
		trimHead := min64(availHead, trimNeeded)
		trimTail := min64(availTail, trimNeeded-trimHead)
		speech := sourceDurNS - trimHead - trimTail
		res.Level = "L2"
		res.Rate = rate
		res.TrimInNS, res.TrimOutNS = trimHead, trimTail
		res.SpeechDurationNS = speech
		res.ResultDurationNS = int64(math.Round(float64(speech) / rate))
		return res
	}

	// L2F：钳界+修剪仍放不下时，允许使用更宽但仍有硬上限的保音高变速，
	// 并可占用句间停顿（LimitNS 之内，已扣除 80ms 保护间隔），
	// 把完整语音放进可用区间。这是「不重叠也不截断」的兜底级。
	// 可用区间以语音时长封顶：绝不为了填窗口而拖慢音频。
	usable := window
	if pause := target.LimitNS - target.StartNS; pause > usable {
		usable = pause
	}
	trimHead := min64(availHead, trimmable(head, opts.TrimGuardNS))
	trimTail := min64(availTail, trimmable(tail, opts.TrimGuardNS))
	speech := sourceDurNS - trimHead - trimTail
	if usable > speech {
		usable = speech
	}
	forceRate := float64(speech) / float64(usable)
	if window >= minForcedWindowNS && forceRate <= opts.HardMaxRate {
		res.Level = "L2F"
		res.Rate = forceRate
		res.TrimInNS, res.TrimOutNS = trimHead, trimTail
		res.SpeechDurationNS = speech
		res.ResultDurationNS = usable
		if usable > window {
			res.SpillNS = usable - window
		}
		return res
	}

	// L3：连强制适配都放不下。回到原速、保留完整语音，越界如实报告，
	// 由用户决定精简文案、重新生成或手动调整——绝不自动截断。
	res.Level = "L3"
	res.Rate = 1
	res.SpeechDurationNS = sourceDurNS
	res.ResultDurationNS = sourceDurNS
	res.OverflowNS = sourceDurNS - window
	res.SpillNS = res.OverflowNS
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
// 不允许按固定间隔猜测）。samples 是单声道 PCM；sampleRate 是采样率。
//
// 判定：连续 silentFrames 个样本的绝对值都低于 threshold 视为静音。
// 返回的谷按时间顺序排列，首尾的谷即可裁剪的候选。
//
// 谷位置用有理数换算（sampleIdx × 1e9 ÷ sampleRate），不做
// 「先除后乘」的 int64(1e9/rate) 单采样纳秒近似——后者在长音频上
// 会产生累积误差（方案 §3.4 风险 D）。
func DetectValleys(samples []float32, threshold float32, silentFrames int, sampleRate int) []Valley {
	if len(samples) == 0 || silentFrames <= 0 || sampleRate <= 0 {
		return nil
	}
	sampleToNS := func(idx int64) int64 {
		if idx <= 0 {
			return 0
		}
		const sec = int64(1_000_000_000)
		if idx > math.MaxInt64/sec {
			return math.MaxInt64
		}
		return idx * sec / int64(sampleRate)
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
				InNS:  sampleToNS(int64(runStart)),
				OutNS: sampleToNS(int64(i)),
			})
		}
		runStart = -1
	}
	if runStart >= 0 && len(samples)-runStart >= silentFrames {
		out = append(out, Valley{
			InNS:  sampleToNS(int64(runStart)),
			OutNS: sampleToNS(int64(len(samples))),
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
