package app

import (
	"DubMan/internal/align"
	"DubMan/internal/media"
	"DubMan/internal/model"
)

// 逐句配音的自动时长对齐（方案 §7.4）。
//
// 对齐在“生成完成 → 进入时间轴”之间执行：L0 原样 / L1 保音高变速 ±12% /
// L2 裁剪首尾静音谷（单次 ≤150ms，累计 ≤20%）/ L3 保留完整音频并标记
// overflow。不修改 Line.Start/End；AlignmentRecord 保留原始时长，可回退。

// takeAligner 封装对齐所需的阈值设置与静音谷检测。
// 工作轨同步与版本快照两条链路共用同一套逻辑，保证结果一致。
type takeAligner struct {
	// enabled 返回“自动时长对齐”开关；false 时只做 L0 判定（保持原始韵律）。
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
// 逐句 take 只有几秒，解码成本可接受；解码失败返回 nil（走 L1/L3）。
func (al *takeAligner) valleys(svc *media.Service, path string) []align.Valley {
	if svc == nil || path == "" {
		return nil
	}
	samples, sampleRate, err := svc.MonoPCM(path)
	if err != nil || sampleRate <= 0 || len(samples) == 0 {
		return nil
	}
	nsPerSample := int64(1e9 / sampleRate)
	minFrames := sampleRate * 120 / 1000 // 120ms
	return align.DetectValleys(samples, 0.0056, minFrames, nsPerSample)
}

// alignedPlacement 是对齐后的 Clip 摆放参数。
type alignedPlacement struct {
	StartNS     int64
	SourceInNS  int64
	SourceOutNS int64
	Rate        float64
	Level       string
	OverflowNS  int64
	// SourceDurationNS 是对齐前的原始音频时长（回退依据）。
	SourceDurationNS int64
}

// applyTake 对单句配音做对齐并写入 AlignmentRecord。
// reuse 为 true 时优先复用项目里已有的记录（版本快照链路，同一素材
// 不应重复计算）；sync 链路在新生成后调用，总是重新计算。
func (al *takeAligner) applyTake(p *project, ln *line, durNS int64, reuse bool, svc *media.Service) alignedPlacement {
	target := align.Target{StartNS: model.SecondsToNS(ln.Start), EndNS: model.SecondsToNS(ln.End)}
	if reuse {
		if r, ok := p.AlignmentFor(ln.ID); ok &&
			r.SourceDurationNS == durNS && r.TargetStartNS == target.StartNS && r.TargetEndNS == target.EndNS {
			// 记录与当前素材/目标完全吻合：从记录还原摆放，不重算。
			return alignedPlacement{
				StartNS:          r.ResultStartNS,
				SourceInNS:       r.PauseTrimInNS,
				SourceOutNS:      r.SourceDurationNS - r.PauseTrimOutNS,
				Rate:             r.Rate,
				Level:            r.Level,
				OverflowNS:       r.OverflowNS,
				SourceDurationNS: r.SourceDurationNS,
			}
		}
	}
	// 只有既不在 L0 带内、也不在 L1 带内的句子才可能进入 L2，
	// 此时才值得解码 PCM 做静音谷检测。
	var valleys []align.Valley
	if al.options().Enabled && !fitsL0OrL1(durNS, target) {
		valleys = al.valleys(svc, ln.TakePath)
	}
	res := align.Align(durNS, target, valleys, al.options())
	p.SetAlignment(model.AlignmentRecord{
		LineID:           ln.ID,
		AssetID:          takeAssetID(ln.ID),
		TargetStartNS:    target.StartNS,
		TargetEndNS:      target.EndNS,
		Level:            res.Level,
		Rate:             res.Rate,
		PauseTrimInNS:    res.TrimInNS,
		PauseTrimOutNS:   res.TrimOutNS,
		SourceDurationNS: res.SourceDurationNS,
		ResultStartNS:    target.StartNS,
		ResultDurationNS: res.ResultDurationNS,
		OverflowNS:       res.OverflowNS,
	})
	return placementFromResult(res, target.StartNS)
}

func fitsL0OrL1(srcDur int64, target align.Target) bool {
	if target.EndNS <= target.StartNS || srcDur <= 0 {
		return true
	}
	targetDur := target.EndNS - target.StartNS
	diff := srcDur - targetDur
	if diff < 0 {
		diff = -diff
	}
	l0 := int64(float64(targetDur) * 0.03)
	if 80_000_000 > l0 {
		l0 = 80_000_000
	}
	if diff <= l0 {
		return true
	}
	rate := float64(srcDur) / float64(targetDur)
	return rate >= 0.88 && rate <= 1.12
}

// placementFromRecord 把对齐结果换算成 Clip 摆放：
//   - 语音起点对齐台词起点（StartNS = Line.Start）；
//   - L2 的裁剪落在素材内部区间（SourceIn/SourceOut），Clip.StartNS 不动；
//   - L3 保留完整音频，允许越过台词区间。
func placementFromResult(res align.Result, startNS int64) alignedPlacement {
	p := alignedPlacement{
		StartNS:          startNS,
		SourceInNS:       res.TrimInNS,
		SourceOutNS:      res.SourceDurationNS - res.TrimOutNS,
		Rate:             res.Rate,
		Level:            res.Level,
		OverflowNS:       res.OverflowNS,
		SourceDurationNS: res.SourceDurationNS,
	}
	if p.SourceOutNS < p.SourceInNS {
		p.SourceOutNS = p.SourceInNS
	}
	return p
}
