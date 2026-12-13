package app

import (
	"strings"

	"DubMan/internal/align"
	"DubMan/internal/media"
	"DubMan/internal/model"
)

// 逐句配音的语速跟随（方案 §7.4/§F4/§G5：自然度优先，完整性优先）。
//
// 克隆出来的每句配音，播放速度应当与原片该句接近。原片每句语速都不同，
// 所以速率逐句计算，没有全局语速参数：
//
//	L0 原速留白  与台词区间相差 ≤ max(区间×3%, 80ms) 或明显偏短 → 原速播放
//	L1 带内变速  语速差在 ±12% 保音高变速带内 → 恰好适配台词区间
//	L2 钳界修剪  超出变速带 → 钳到带上限，再裁掉首尾有界静音补差
//	L2F 强制适配  仍放不下 → 用更宽但仍有硬上限的保音高变速压进台词区间，
//	             绝不占用句间停顿（句间留白原样保留）
//	L3 完整保留  仍放不下 → 原速保留完整语音并标记 overflow 冲突
//
// 不修改 Line.Start/End；AlignmentRecord 保留原始时长，可回退。
// 下一句起点与视频末尾（LimitNS）只是冲突参考，不参与拟合、不是裁剪边界，
// 也不允许用来放长配音。

// alignGuardNS 是两句配音之间保留的最小间隔：片段最多顶到下一句起点前 80ms，
// 避免两条人声首尾相接听起来像同一口气。
const alignGuardNS = int64(80_000_000)

// takeAligner 封装对齐所需的阈值设置与静音谷检测。
// 工作轨同步与版本快照两条链路共用同一套逻辑，保证结果一致。
type takeAligner struct {
	// enabled 返回“自动时长对齐”开关；false 时只做判定（保持原始韵律）。
	enabled func() bool
	// modelID 返回当前 TTS 模型标识，写入素材派生链。
	modelID func() string
}

func newTakeAligner() *takeAligner { return &takeAligner{} }

// bind 注入依赖（在 New 里完成；独立构造时保持零值安全）。
func (al *takeAligner) bind(enabled func() bool, modelID func() string) {
	al.enabled, al.modelID = enabled, modelID
}

func (al *takeAligner) options() align.Options {
	enabled := true
	if al.enabled != nil {
		enabled = al.enabled()
	}
	return align.Options{Enabled: enabled}
}

func (al *takeAligner) model() string {
	if al.modelID == nil {
		return ""
	}
	return al.modelID()
}

// valleys 解码配音 WAV 并检测静音谷。
// 阈值 -45dBFS（≈0.0056）；静音段至少 120ms 才成谷，避免把短停顿裁掉。
// 逐句 take 只有几秒，解码成本可接受；解码失败返回 nil（只少了首尾静音裁剪）。
func (al *takeAligner) valleys(svc *media.Service, path string) []align.Valley {
	if svc == nil || path == "" {
		return nil
	}
	samples, sampleRate, err := svc.MonoPCM(path)
	if err != nil || sampleRate <= 0 || len(samples) == 0 {
		return nil
	}
	minFrames := sampleRate * 120 / 1000 // 120ms
	return align.DetectValleys(samples, 0.0056, minFrames, sampleRate)
}

// alignedPlacement 是对齐后的 Clip 摆放参数。
type alignedPlacement struct {
	StartNS     int64
	SourceInNS  int64
	SourceOutNS int64
	Rate        float64
	Level       string
	OverflowNS  int64
	SpillNS     int64
	// SourceDurationNS 是对齐前的原始音频时长（回退依据）。
	SourceDurationNS int64
}

// alignTargetFor 计算一句台词的目标区间与冲突参考边界。
//
// 参考边界 = min(下一句同说话人的起点 − 保护间隔, 节目末尾)。只用“同说话人”的
// 下一句：不同说话人在原片里本来就可以同时说话，不能互相挤占。
// 下一句不看是否已生成——它迟早会被生成，现在就要给本句留出位置。
// 注意：参考边界只用于冲突记录与 UI 展示（方案 §5.8），不是拟合目标，
// 更不是裁剪边界——对齐会严格把配音压在台词区间内，不占用这段停顿。
func alignTargetFor(p *project, ln *line) align.Target {
	start, end := ln.TargetStartNS, ln.TargetEndNS
	if end <= start {
		start = model.SecondsToNS(ln.Start)
		end = model.SecondsToNS(ln.End)
	}
	limit := int64(0)
	if p.Timeline.DurationNS > 0 {
		limit = p.Timeline.DurationNS
	}
	next := int64(0)
	for i := range p.Lines {
		other := &p.Lines[i]
		if other.ID == ln.ID || other.SpeakerID != ln.SpeakerID {
			continue
		}
		if strings.TrimSpace(other.Text) == "" {
			// 空台词是占位行，不会生成配音，不占位置。
			continue
		}
		s := other.TargetStartNS
		if s <= 0 {
			s = model.SecondsToNS(other.Start)
		}
		if s > start && (next == 0 || s < next) {
			next = s
		}
	}
	if next > 0 {
		if guarded := next - alignGuardNS; guarded > 0 && (limit == 0 || guarded < limit) {
			limit = guarded
		}
	}
	return align.Target{StartNS: start, EndNS: end, LimitNS: limit}
}

// applyTake 对单句配音做对齐并写入 AlignmentRecord。
// reuse 为 true 时优先复用项目里已有的记录（版本快照链路，同一素材
// 不应重复计算）；sync 链路在新生成后调用，总是重新计算。
func (al *takeAligner) applyTake(p *project, ln *line, durNS int64, reuse bool, svc *media.Service) alignedPlacement {
	target := alignTargetFor(p, ln)
	if reuse {
		// 只有算法版本、素材、目标区间与可占用上限全部吻合才复用；
		// 任何一项变了都必须重算，否则旧结论会被当成新算法的结果。
		if r, ok := p.AlignmentFor(ln.ID); ok &&
			r.Schema == model.AlignmentSchema &&
			r.SourceDurationNS == durNS &&
			r.TargetStartNS == target.StartNS && r.TargetEndNS == target.EndNS &&
			r.LimitNS == target.LimitNS {
			return alignedPlacement{
				StartNS:          r.ResultStartNS,
				SourceInNS:       r.PauseTrimInNS,
				SourceOutNS:      r.SourceDurationNS - r.PauseTrimOutNS,
				Rate:             r.Rate,
				Level:            r.Level,
				OverflowNS:       r.OverflowNS,
				SpillNS:          r.SpillNS,
				SourceDurationNS: r.SourceDurationNS,
			}
		}
	}
	// 首尾静音裁剪对每一句都有意义（语音起点对齐台词起点、去掉 TTS 的
	// 头部/尾部空白），所以只要启用对齐就检测静音谷。
	var valleys []align.Valley
	if al.options().Enabled {
		if take, ok := ln.ActiveTake(); ok {
			valleys = al.valleys(svc, take.Path)
		}
	}
	res := align.Align(durNS, target, valleys, al.options())
	p.SetAlignment(model.AlignmentRecord{
		LineID:           ln.ID,
		AssetID:          takeAssetID(ln.ID),
		TargetStartNS:    target.StartNS,
		TargetEndNS:      target.EndNS,
		LimitNS:          target.LimitNS,
		Level:            res.Level,
		Rate:             res.Rate,
		Schema:           model.AlignmentSchema,
		PauseTrimInNS:    res.TrimInNS,
		PauseTrimOutNS:   res.TrimOutNS,
		SourceDurationNS: res.SourceDurationNS,
		SpeechDurationNS: res.SpeechDurationNS,
		ResultStartNS:    target.StartNS,
		ResultDurationNS: res.ResultDurationNS,
		SpillNS:          res.SpillNS,
		OverflowNS:       res.OverflowNS,
	})
	return placementFromResult(res, target.StartNS)
}

// placementFromResult 把对齐结果换算成 Clip 摆放：
//   - 语音起点对齐台词起点（StartNS = Line.Start）；
//   - 首尾静音裁剪落在素材内部区间（SourceIn/SourceOut），Clip.StartNS 不动；
//   - 生成音频收在台词区间内：超出时保音高变速适配，绝不占用下一句之前的留白。
func placementFromResult(res align.Result, startNS int64) alignedPlacement {
	p := alignedPlacement{
		StartNS:          startNS,
		SourceInNS:       res.TrimInNS,
		SourceOutNS:      res.SourceDurationNS - res.TrimOutNS,
		Rate:             res.Rate,
		Level:            res.Level,
		OverflowNS:       res.OverflowNS,
		SpillNS:          res.SpillNS,
		SourceDurationNS: res.SourceDurationNS,
	}
	if p.SourceOutNS < p.SourceInNS {
		p.SourceOutNS = p.SourceInNS
	}
	return p
}
