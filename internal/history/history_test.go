package history

import (
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/model"
)

func sampleProject() model.Project {
	return model.Project{
		ID: "p1", Name: "测试",
		Speakers: []model.Speaker{{ID: "sp1", Name: "说话人1", VoiceID: "v1"}},
		Lines:    []model.Line{{ID: 1, SpeakerID: "sp1", Text: "你好", Start: 1, End: 2, Status: model.TakeReady, Takes: []model.Take{{ID: "take-1", Path: "/tmp/take1.wav", Status: model.TakeReady}}, ActiveTakeID: "take-1"}},
		Assets: []model.Asset{
			{ID: "take_1", Type: model.AssetAudio, Path: "/tmp/take1.wav", DurationNS: 1e9, Audio: &model.AudioFormat{SampleRate: 24000, Channels: 1}},
			{ID: "take_2", Type: model.AssetAudio, Path: "/tmp/take2.wav", DurationNS: 2e9},
		},
		Timeline: model.Timeline{
			DurationNS: 60e9, Version: 3,
			Tracks: []model.Track{{
				ID: "track_version_v1", Name: "v1", Type: model.TrackAudio, Enabled: true, Volume: 1,
				Clips: []model.Clip{{ID: "clip_take_1", AssetID: "take_1", LineID: "1", StartNS: 1e9, SourceOutNS: 1e9, Volume: 1, Enabled: true}},
			}},
		},
		AudioTracks: []model.AudioTrack{{ID: "v1", Name: "v1", File: "/tmp/v1.wav"}},
	}
}

func TestCaptureRestoreRoundTrip(t *testing.T) {
	p := sampleProject()
	before := Capture(&p)
	// 一系列修改。
	p.Timeline.Tracks[0].Clips[0].StartNS = 5e9
	p.Timeline.Version++
	p.Lines[0].Text = "改过的台词"
	p.Assets = p.Assets[:1]
	p.Speakers[0].VoiceID = ""
	if Equal(before, Capture(&p)) {
		t.Fatal("修改后快照应不同")
	}
	before.Restore(&p)
	after := Capture(&p)
	if !Equal(before, after) {
		t.Fatal("恢复后与快照不一致")
	}
	if p.Timeline.Tracks[0].Clips[0].StartNS != 1e9 || p.Lines[0].Text != "你好" ||
		len(p.Assets) != 2 || p.Speakers[0].VoiceID != "v1" {
		t.Fatal("恢复的字段值不正确")
	}
}

func TestUndoRedoFlow(t *testing.T) {
	s := NewStack(0, 0, nil)
	p := sampleProject()

	move := func(startNS int64) *Command {
		before := Capture(&p)
		p.Timeline.Tracks[0].Clips[0].StartNS = startNS
		p.Timeline.Version++
		return &Command{Desc: "移动配音片段", Before: before, After: Capture(&p)}
	}

	if !s.Push(move(2e9)) {
		t.Fatal("push failed")
	}
	if !s.Push(move(3e9)) {
		t.Fatal("push failed")
	}
	if s.Len() != 2 || !s.CanUndo() || s.CanRedo() {
		t.Fatalf("stack state wrong: len=%d undo=%v redo=%v", s.Len(), s.CanUndo(), s.CanRedo())
	}

	cmd := s.Undo()
	if cmd == nil || cmd.After.Timeline.Tracks[0].Clips[0].StartNS != 3e9 {
		t.Fatal("undo returned wrong command")
	}
	cmd.Before.Restore(&p)
	if p.Timeline.Tracks[0].Clips[0].StartNS != 2e9 || !s.CanRedo() {
		t.Fatal("undo did not restore before-state")
	}

	cmd = s.Undo()
	if cmd == nil {
		t.Fatal("second undo missing")
	}
	cmd.Before.Restore(&p)
	if s.CanUndo() {
		t.Fatal("should be at stack bottom")
	}
	if p.Timeline.Tracks[0].Clips[0].StartNS != 1e9 {
		t.Fatal("second undo wrong position")
	}

	cmd = s.Redo()
	if cmd == nil {
		t.Fatal("redo missing")
	}
	cmd.After.Restore(&p)
	if p.Timeline.Tracks[0].Clips[0].StartNS != 2e9 {
		t.Fatal("redo wrong position")
	}
}

func TestPushTruncatesRedoBranch(t *testing.T) {
	s := NewStack(0, 0, nil)
	p := sampleProject()
	step := func(v int64) *Command {
		before := Capture(&p)
		p.Timeline.Tracks[0].Clips[0].StartNS = v
		return &Command{Desc: "edit", Before: before, After: Capture(&p)}
	}
	s.Push(step(2))
	s.Push(step(3))
	s.Undo() // 回到 step(2)
	if !s.CanRedo() {
		t.Fatal("redo branch missing")
	}
	// 重做分支已截断：撤销应该从 7 回到 push 前的状态 3。
	s.Push(step(7))
	if s.CanRedo() {
		t.Fatal("push must truncate redo branch")
	}
	cmd := s.Undo()
	if cmd.Before.Timeline.Tracks[0].Clips[0].StartNS != 3 {
		t.Fatalf("undo after truncation wrong: %d", cmd.Before.Timeline.Tracks[0].Clips[0].StartNS)
	}
}

func TestPushIgnoresNoOp(t *testing.T) {
	s := NewStack(0, 0, nil)
	p := sampleProject()
	before := Capture(&p)
	if s.Push(&Command{Desc: "no-op", Before: before, After: Capture(&p)}) {
		t.Fatal("no-op command must be ignored")
	}
	if s.Len() != 0 || s.CanUndo() {
		t.Fatal("stack should be empty")
	}
}

func TestLimitEvictsOldest(t *testing.T) {
	s := NewStack(3, 0, nil)
	p := sampleProject()
	for i := 1; i <= 5; i++ {
		before := Capture(&p)
		p.Timeline.Tracks[0].Clips[0].StartNS = int64(i) * 1e9
		p.Timeline.Version++
		s.Push(&Command{Desc: "edit", Before: before, After: Capture(&p)})
	}
	if s.Len() != 3 {
		t.Fatalf("len = %d, want 3（超过上限淘汰最早的命令）", s.Len())
	}
	// 最早的两次编辑（step1、step2）已淘汰。
	// 栈内为 step3/4/5；Undo 返回 step5，其 Before 是 step4 之后的状态（4s）。
	cmd := s.Undo()
	if got := cmd.Before.Timeline.Tracks[0].Clips[0].StartNS; got != 4e9 {
		t.Fatalf("latest undoable before-state = %d, want 4s", got)
	}
	// 再撤销两次应回到 step3 的 Before（step2 之后 = 2s），这就是最早可回退点。
	s.Undo()
	oldest := s.Undo()
	if got := oldest.Before.Timeline.Tracks[0].Clips[0].StartNS; got != 2e9 {
		t.Fatalf("earliest undoable state = %d, want 2s", got)
	}
	if s.CanUndo() {
		t.Fatal("no more undoable commands expected")
	}
}

func TestTombstonesEvictedOnClose(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "old.wav")
	if err := os.WriteFile(victim, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	evicted := make(chan string, 4)
	s := NewStack(0, 0, func(paths []string) {
		for _, p := range paths {
			evicted <- p
		}
	})
	proj := sampleProject()
	before, after := Capture(&proj), Capture(&proj)
	after.AudioTracks = nil
	s.Push(&Command{Desc: "删除版本", Before: before, After: after, Tombstones: []string{victim}})
	s.Close()
	select {
	case got := <-evicted:
		if got != victim {
			t.Fatalf("evicted %s, want %s", got, victim)
		}
	default:
		t.Fatal("close must flush tombstones to eviction callback")
	}
}

func TestMemoryLimitEvicts(t *testing.T) {
	// 极小的内存上限：入栈多条后必须开始淘汰。
	s := NewStack(100, 1, nil) // 1 字节上限
	p := sampleProject()
	for i := 1; i <= 3; i++ {
		before := Capture(&p)
		p.Timeline.Version++
		s.Push(&Command{Desc: "edit", Before: before, After: Capture(&p)})
	}
	if s.Len() > 2 {
		t.Fatalf("len = %d，内存上限应触发淘汰", s.Len())
	}
}
