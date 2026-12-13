package app

import (
	"testing"
	"DubMan/internal/model"
)

func TestLineFits(t *testing.T) {
	cases := []struct {
		name              string
		start, end, total float64
		want              bool
	}{
		{"inside", 1, 2, 10, true},
		{"zero length", 1, 1, 10, false},
		{"backwards", 2, 1, 10, false},
		{"negative", -1, 2, 10, false},
		{"past video", 9, 11, 10, false},
		{"unknown duration", 30, 40, 0, true},
	}
	for _, tc := range cases {
		if got := lineFits(tc.start, tc.end, tc.total); got != tc.want {
			t.Errorf("%s: lineFits(%v, %v, %v) = %v, want %v", tc.name, tc.start, tc.end, tc.total, got, tc.want)
		}
	}
}

func TestInsertLineAfterUsesGap(t *testing.T) {
	lines := []line{
		{ID: 1, SpeakerID: "s1", Start: 0, End: 2, Text: "一", Status: takeReady},
		{ID: 2, SpeakerID: "s2", Start: 3, End: 5, Text: "二", Status: takeReady},
	}
	got, created, ok := insertLineAfter(lines, 1, 3, 10)
	if !ok {
		t.Fatal("insert failed despite an open gap")
	}
	if len(got) != 3 {
		t.Fatalf("line count = %d, want 3", len(got))
	}
	if created.SpeakerID != "s1" || created.Status != takePending || created.Text != "" {
		t.Fatalf("new line inherits wrong role or content: %#v", created)
	}
	if created.Start < 2 || created.End > 3 {
		t.Fatalf("new line does not sit in the gap: %#v", created)
	}
	if got[1].ID != 3 {
		t.Fatalf("line was not inserted after its anchor: %#v", got)
	}
}

func TestInsertLineAfterRefusesTightGap(t *testing.T) {
	lines := []line{
		{ID: 1, SpeakerID: "s1", Start: 0, End: 2},
		{ID: 2, SpeakerID: "s1", Start: 2, End: 4},
	}
	if _, _, ok := insertLineAfter(lines, 1, 3, 10); ok {
		t.Fatal("insert succeeded with no room between lines")
	}
}

func TestSplitLineAtPlayhead(t *testing.T) {
	lines := []line{
		{ID: 1, SpeakerID: "s1", Start: 0, End: 3, Text: "一句话", Status: takeReady, Takes: []model.Take{{ID: "take-1", Path: "/tmp/a.wav", Status: model.TakeReady}}, ActiveTakeID: "take-1"},
	}
	got, created, ok := splitLine(lines, 1, 2, 1.5, 10)
	if !ok {
		t.Fatal("split failed")
	}
	if len(got) != 2 {
		t.Fatalf("line count = %d, want 2", len(got))
	}
	if got[0].ID != 1 || got[0].Start != 0 || got[0].End != 1.5 || got[0].Status != takePending {
		t.Fatalf("first half wrong: %#v", got[0])
	}
	if created.ID != 2 || created.Start != 1.5 || created.End != 3 || created.SpeakerID != "s1" {
		t.Fatalf("second half wrong: %#v", created)
	}
}

func TestSplitLineRejectsEdgeAndOutOfRange(t *testing.T) {
	lines := []line{{ID: 1, SpeakerID: "s1", Start: 1, End: 3}}
	for _, at := range []float64{1.05, 2.95, 5} {
		if _, _, ok := splitLine(lines, 1, 2, at, 10); ok {
			t.Errorf("split succeeded at %v", at)
		}
	}
	if _, _, ok := splitLine(lines, 1, 2, 2, 2.5); ok {
		t.Error("split succeeded past the video duration")
	}
}

func TestMergeWithPrevJoinsSameSpeaker(t *testing.T) {
	lines := []line{
		{ID: 1, SpeakerID: "s1", Start: 0, End: 2, Text: "你好", Status: takeReady, Takes: []model.Take{{ID: "take-1", Path: "/tmp/a.wav", Status: model.TakeReady}}, ActiveTakeID: "take-1"},
		{ID: 2, SpeakerID: "s1", Start: 2, End: 4, Text: "世界", Status: takeReady, Takes: []model.Take{{ID: "take-2", Path: "/tmp/b.wav", Status: model.TakeReady}}, ActiveTakeID: "take-2"},
		{ID: 3, SpeakerID: "s1", Start: 5, End: 6, Text: "后面"},
	}
	got, merged, ok := mergeWithPrev(lines, 2, 4)
	if !ok {
		t.Fatal("merge failed")
	}
	if len(got) != 2 {
		t.Fatalf("line count = %d, want 2", len(got))
	}
	if merged.ID != 4 || merged.Start != 0 || merged.End != 4 || merged.Text != "你好世界" {
		t.Fatalf("merged line wrong: %#v", merged)
	}
	if merged.Status != takePending || len(merged.Takes) != 0 || merged.ActiveTakeID != "" {
		t.Fatalf("merged line kept stale generation: %#v", merged)
	}
	for _, ln := range got {
		if ln.ID == 1 || ln.ID == 2 {
			t.Fatalf("old line survived the merge: %#v", got)
		}
	}
}

func TestMergeWithPrevRefusesOtherSpeaker(t *testing.T) {
	lines := []line{
		{ID: 1, SpeakerID: "s1", Start: 0, End: 2},
		{ID: 2, SpeakerID: "s2", Start: 2, End: 4},
	}
	if _, _, ok := mergeWithPrev(lines, 2, 3); ok {
		t.Fatal("merged lines belonging to different speakers")
	}
}

func TestJoinScript(t *testing.T) {
	cases := []struct{ a, b, want string }{
		{"你好", "世界", "你好世界"},
		{"hello", "world", "hello world"},
		{"", "world", "world"},
		{"hello", "", "hello"},
		{"你好", "world", "你好world"},
	}
	for _, tc := range cases {
		if got := joinScript(tc.a, tc.b); got != tc.want {
			t.Errorf("joinScript(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestRemoveLine(t *testing.T) {
	lines := []line{{ID: 1}, {ID: 2}, {ID: 3}}
	got, removed, ok := removeLine(lines, 2)
	if !ok || removed.ID != 2 {
		t.Fatalf("remove failed: ok=%v removed=%#v", ok, removed)
	}
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 3 {
		t.Fatalf("remove produced %#v", got)
	}
	if _, _, ok := removeLine(lines, 9); ok {
		t.Fatal("removed a line that does not exist")
	}
}

func TestScriptLineIDsFiltersAndSorts(t *testing.T) {
	a := newApp()
	a.projects.Set([]project{{
		ID: "p", Duration: 10,
		Lines: []line{
			{ID: 3, SpeakerID: "s1", Start: 4, End: 6},
			{ID: 1, SpeakerID: "s2", Start: 0, End: 2},
			{ID: 2, SpeakerID: "s1", Start: 2, End: 3},
		},
	}})
	a.openID.Set("p")

	got := a.scriptLineIDs("s1")
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("s1 lines = %v, want [2 3]", got)
	}
	got = a.scriptLineIDs("all")
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("all lines = %v, want [1 2 3] by start time", got)
	}
}

func TestMoveLineSelectionFollowsRoleTab(t *testing.T) {
	a := newApp()
	defer a.Close()
	a.projects.Set([]project{{
		ID: "p", Duration: 10,
		Speakers: []speaker{{ID: "s1", Name: "旁白"}, {ID: "s2", Name: "主角"}},
		Lines: []line{
			{ID: 1, SpeakerID: "s1", Start: 0, End: 2},
			{ID: 2, SpeakerID: "s2", Start: 2, End: 4},
			{ID: 3, SpeakerID: "s1", Start: 4, End: 6},
		},
	}})
	a.openID.Set("p")
	a.scriptRole.Set("s1")

	a.moveLineSelection(1)
	if a.selLine.Peek() != 1 {
		t.Fatalf("first down selected %d, want 1", a.selLine.Peek())
	}
	a.moveLineSelection(1)
	if a.selLine.Peek() != 3 {
		t.Fatalf("second down selected %d, want 3", a.selLine.Peek())
	}
	a.moveLineSelection(1)
	if a.selLine.Peek() != 3 {
		t.Fatalf("down past the end selected %d, want 3", a.selLine.Peek())
	}
	a.moveLineSelection(-1)
	if a.selLine.Peek() != 1 {
		t.Fatalf("up selected %d, want 1", a.selLine.Peek())
	}

	a.scriptRole.Set("all")
	a.moveLineSelection(1)
	if a.selLine.Peek() != 2 || a.selSpeaker.Peek() != "s2" || a.playhead.Peek() != 2 {
		t.Fatalf("all tab down = line %d speaker %q playhead %v, want line 2 / s2 / 2",
			a.selLine.Peek(), a.selSpeaker.Peek(), a.playhead.Peek())
	}
}
