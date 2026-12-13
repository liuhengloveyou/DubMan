package app

import (
	"testing"

	"DubMan/internal/media"
	"DubMan/internal/model"
)

// 生成音频比台词区间长时，必须靠保音高变速收进区间，
// 不能借用下一句之前的停顿把片段放长——否则时间线会越播越赶。
func TestTakeAlignmentNeverStretchesIntoInterLinePause(t *testing.T) {
	p := project{
		Duration: 30,
		Timeline: model.Timeline{DurationNS: model.SecondsToNS(30)},
		Lines: []line{
			{
				ID: 1, SpeakerID: "s1", Text: "第一句",
				Start: 10, End: 15,
				TargetStartNS: model.SecondsToNS(10), TargetEndNS: model.SecondsToNS(15),
			},
			{
				// 同说话人下一句 16s 开始，中间留 1s 停顿。
				ID: 2, SpeakerID: "s1", Text: "第二句",
				Start: 16, End: 20,
				TargetStartNS: model.SecondsToNS(16), TargetEndNS: model.SecondsToNS(20),
			},
		},
	}
	al := newTakeAligner()
	al.bind(func() bool { return true }, func() string { return "test-model" })

	// 6s 的生成语音要放进 5s 的台词区间：1.2x 在强制适配硬上限内。
	placement := al.applyTake(&p, &p.Lines[0], model.SecondsToNS(6), false, media.New())

	if got, want := placement.StartNS, model.SecondsToNS(10); got != want {
		t.Fatalf("clip start = %d, want line start %d", got, want)
	}
	if placement.Level != model.AlignL2F {
		t.Fatalf("level = %q, want %q", placement.Level, model.AlignL2F)
	}
	clip := model.Clip{
		StartNS:    placement.StartNS,
		SourceInNS: placement.SourceInNS, SourceOutNS: placement.SourceOutNS,
		PlaybackRate: placement.Rate,
	}
	end := clip.EndNS()
	if want := model.SecondsToNS(15); end < want-1_000_000 || end > want+1_000_000 {
		t.Fatalf("clip end = %d, want台词区间结束 %d（不得占用句间停顿）", end, want)
	}

	record, ok := p.AlignmentFor(1)
	if !ok {
		t.Fatal("alignment record missing")
	}
	if record.Schema != model.AlignmentSchema {
		t.Fatalf("record schema = %d, want %d", record.Schema, model.AlignmentSchema)
	}
	if record.SpillNS != 0 {
		t.Fatalf("spill = %d, want 0（句间停顿不被占用）", record.SpillNS)
	}
	if got, want := record.ResultDurationNS, model.SecondsToNS(5); got != want {
		t.Fatalf("result duration = %d, want %d", got, want)
	}
	if record.LimitNS != model.SecondsToNS(16)-alignGuardNS {
		t.Fatalf("limit = %d, want 冲突参考 %d", record.LimitNS, model.SecondsToNS(16)-alignGuardNS)
	}
}
