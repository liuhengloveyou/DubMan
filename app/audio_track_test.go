package app

import (
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/model"
)

// 每条音频轨都有选择框与删除入口；普通音频轨（非已保存版本）
// 的删除也必须走墓碑式可撤销流程（方案 §9.4 / §9.5）。
func TestPlainAudioTrackSelectAndDelete(t *testing.T) {
	a, tt, _ := setupGenerationTest(t)
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(a.userData, "bgm.wav")
	if err := writeSilenceWAV(wav); err != nil {
		t.Fatal(err)
	}
	a.update(func(p *project) {
		p.Assets = append(p.Assets, model.Asset{
			ID: "asset_bgm", Type: model.AssetAudio, Name: "伴奏", Path: wav, DurationNS: 2e9,
		})
		p.Timeline = model.Timeline{DurationNS: 12e9, Version: 1, Tracks: []model.Track{
			{ID: "track_video", Name: "视频", Type: model.TrackVideo, Enabled: true, Volume: 1},
			{ID: "track_bgm", Name: "伴奏", Type: model.TrackAudio, Enabled: true, Volume: 1,
				Clips: []model.Clip{{ID: "clip_bgm", AssetID: "asset_bgm", StartNS: 0, SourceOutNS: 2e9, Volume: 1, Enabled: true}}},
		}}
	})
	tt.Frame()

	if err := tt.Click("选择播放音轨：伴奏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.audioTrackSel.Peek(); got != "track_bgm" {
		t.Fatalf("selection = %q, want track_bgm", got)
	}
	cur := a.currentPeek()
	if len(cur.Timeline.Tracks) != 2 || !cur.Timeline.Tracks[1].Enabled || cur.Timeline.Tracks[1].Muted {
		t.Fatalf("selected plain track not enabled: %+v", cur.Timeline.Tracks)
	}

	if err := tt.Hover("选择播放音轨：伴奏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除音轨"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cur = a.currentPeek()
	for _, tr := range cur.Timeline.Tracks {
		if tr.ID == "track_bgm" {
			t.Fatal("plain audio track was not removed")
		}
	}
	for _, as := range cur.Assets {
		if as.ID == "asset_bgm" {
			t.Fatal("exclusive asset was not unlinked")
		}
	}
	if _, err := os.Stat(wav); !os.IsNotExist(err) {
		t.Fatalf("exclusive file should be deleted with the track: %v", err)
	}
	if got := a.audioTrackSel.Peek(); got != audioTrackOriginal {
		t.Fatalf("selection after delete = %q, want original", got)
	}

	if err := tt.Click("撤销上一步编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cur = a.currentPeek()
	found := false
	for _, tr := range cur.Timeline.Tracks {
		if tr.ID == "track_bgm" {
			found = true
		}
	}
	if !found {
		t.Fatal("undo did not restore the audio track")
	}
	if _, err := os.Stat(wav); err != nil {
		t.Fatalf("undo should restore the deleted file: %v", err)
	}
}
