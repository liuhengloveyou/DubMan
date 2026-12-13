package transcribe

import (
	"reflect"
	"testing"
)

func TestBuildCarriesConfidenceAndOverlap(t *testing.T) {
	segments := []Segment{
		{Start: 1.0, End: 2.0, Text: "清晰的一句", Confidence: 0.92},
	}
	// speaker_0 的 turn 覆盖这句话；speaker_1 的 turn 与它重叠 0.5s。
	turns := []Turn{
		{Start: 0.9, End: 2.1, SpeakerID: "speaker_0", Confidence: 0.95},
		{Start: 1.5, End: 2.5, SpeakerID: "speaker_1", Confidence: 0.38},
		{Start: 2.6, End: 3.4, SpeakerID: "speaker_1", Confidence: 0.44},
	}
	got := Build(segments, turns, "", 10)
	if len(got.Lines) != 1 {
		t.Fatalf("lines = %d, want 1: %+v", len(got.Lines), got.Lines)
	}
	ln := got.Lines[0]
	// turn 无文字（hasTurnText=false）：文字与置信度都取 segment 的值。
	if ln.Confidence != 0.92 {
		t.Fatalf("置信度应取归属 segment 的值 0.92: %+v", ln)
	}
	if !ln.Overlapped {
		t.Fatalf("[1,2] 与 speaker_1 的 [1.5,2.5] 重叠 0.5s，应标记 Overlapped: %+v", ln)
	}
	if ln.Speaker != 0 {
		t.Fatalf("重叠时归属仍取重叠最大的说话人: %+v", ln)
	}
}

func TestBuildNoConfidenceMeansNoMarks(t *testing.T) {
	got := Build([]Segment{{Start: 1, End: 2, Text: "一句"}}, []Turn{{Start: 1, End: 2, SpeakerID: "speaker_0"}}, "", 5)
	if len(got.Lines) != 1 {
		t.Fatalf("lines = %d", len(got.Lines))
	}
	if got.Lines[0].Confidence != 0 || got.Lines[0].Overlapped {
		t.Fatalf("模型未提供置信度时应保持零值: %+v", got.Lines[0])
	}
}

func TestBuildUsesSpeakerTurnText(t *testing.T) {
	got := Build(
		[]Segment{{Start: 0, End: 1.2, Text: "你好。"}, {Start: 1.4, End: 2.1, Text: "再见。"}},
		[]Turn{
			{Start: 0, End: 1.2, SpeakerID: "speaker_0", Text: "你好。"},
			{Start: 1.4, End: 2.1, SpeakerID: "speaker_1", Text: "再见。"},
		},
		"", 3,
	)
	if !reflect.DeepEqual(got.Speakers, []string{"speaker_0", "speaker_1"}) {
		t.Fatalf("speakers = %#v", got.Speakers)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("lines = %#v", got.Lines)
	}
	if got.Lines[0].Speaker != 0 || got.Lines[1].Speaker != 1 {
		t.Fatalf("speaker assignment = %#v", got.Lines)
	}
	if got.Lines[0].Text != "你好。" || got.Lines[1].Text != "再见。" {
		t.Fatalf("text = %#v", got.Lines)
	}
}

func TestBuildAssignsSegmentsByOverlap(t *testing.T) {
	got := Build(
		[]Segment{
			{Start: 0, End: 1, Text: "第一句"},
			{Start: 1.1, End: 2, Text: "第二句"},
			{Start: 2.1, End: 3, Text: "第三句"},
		},
		[]Turn{
			{Start: 0, End: 1.1, SpeakerID: "speaker_0"},
			{Start: 1.1, End: 3, SpeakerID: "speaker_1"},
		},
		"", 3,
	)
	if !reflect.DeepEqual(got.Speakers, []string{"speaker_0", "speaker_1"}) {
		t.Fatalf("speakers = %#v", got.Speakers)
	}
	want := []int{0, 1, 1}
	for i, line := range got.Lines {
		if line.Speaker != want[i] {
			t.Fatalf("line %d speaker = %d, want %d (%#v)", i, line.Speaker, want[i], got.Lines)
		}
	}
}

func TestBuildWithoutTurnsUsesSingleSpeaker(t *testing.T) {
	got := Build([]Segment{{Start: 0, End: 1.5, Text: "只有一句话"}}, nil, "", 5)
	if !reflect.DeepEqual(got.Speakers, []string{"speaker_0"}) {
		t.Fatalf("speakers = %#v", got.Speakers)
	}
	if len(got.Lines) != 1 || got.Lines[0].Text != "只有一句话" {
		t.Fatalf("lines = %#v", got.Lines)
	}
}

func TestBuildFallsBackToFullText(t *testing.T) {
	got := Build(nil, nil, "没有时间戳的整段文字", 12)
	if len(got.Lines) != 1 {
		t.Fatalf("lines = %#v", got.Lines)
	}
	if got.Lines[0].Start != 0 || got.Lines[0].End != 12 {
		t.Fatalf("times = %#v", got.Lines[0])
	}
}

func TestBuildMergesAdjacentSameSpeaker(t *testing.T) {
	got := Build(
		[]Segment{
			{Start: 0, End: 0.9, Text: "你好"},
			{Start: 1.0, End: 1.8, Text: "世界"},
		},
		[]Turn{{Start: 0, End: 2, SpeakerID: "speaker_0"}},
		"", 2,
	)
	if len(got.Lines) != 1 || got.Lines[0].Text != "你好世界" {
		t.Fatalf("lines = %#v", got.Lines)
	}
}

func TestBuildClampsToDurationAndDropsEmpty(t *testing.T) {
	got := Build(
		[]Segment{
			{Start: 0, End: 1, Text: "保留"},
			{Start: 1.1, End: 1.2, Text: "太短会被补齐"},
			{Start: 9, End: 10, Text: "越过视频末尾"},
			{Start: 12, End: 13, Text: "整句越界"},
		},
		nil, "", 10,
	)
	if len(got.Lines) == 0 {
		t.Fatal("no lines")
	}
	for _, ln := range got.Lines {
		if ln.Start < 0 || ln.End > 10 || ln.End <= ln.Start {
			t.Fatalf("line outside duration: %#v", ln)
		}
	}
}

func TestBuildEmptyResult(t *testing.T) {
	got := Build(nil, nil, "", 10)
	if len(got.Speakers) != 0 || len(got.Lines) != 0 {
		t.Fatalf("result = %#v", got)
	}
}
