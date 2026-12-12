package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/playback"
	"DubMan/internal/preview"
	"DubMan/internal/timeline"

	"github.com/egoist/mygo/ui"
)

// 统一播放的端到端接线：配音版本选择后必须生成 muxed preview，
// 单个 VideoPlayer 打开该文件，且不再启动独立的时间轴音频会话。
func TestWorkspacePlaysMuxedPreview(t *testing.T) {
	a, tt, dir, _, mux := dubTestApp(t)
	defer a.Close()

	a.timelineMixer = fakeTimelineMixer{}
	a.mixCache = timeline.NewCache(filepath.Join(dir, "mixcache"))
	a.previewDir = filepath.Join(dir, "preview")
	a.previewer = preview.New(a.previewDir, a.timelineMixer, a.mixCache, a.muxer)

	videoPath := filepath.Join(dir, "source.mp4")
	if err := os.WriteFile(videoPath, []byte("fake video"), 0o600); err != nil {
		t.Fatal(err)
	}
	wavPath := filepath.Join(dir, "take.wav")
	if err := os.WriteFile(wavPath, mustWAVBytes(t, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	p := testProject()
	p.ID, p.VideoPath, p.Duration = "p-preview", videoPath, 2
	p.AudioTracks = []model.AudioTrack{{ID: "v1", Name: "配音版本", File: wavPath}}
	p.Assets = []model.Asset{{ID: "asset-v1", Type: model.AssetAudio, Path: wavPath, DurationNS: 2e9}}
	p.Timeline = model.Timeline{
		DurationNS: 2e9, Version: 1,
		Tracks: []model.Track{{
			ID: "track_version_v1", Name: "配音版本", Type: model.TrackAudio,
			Enabled: true, Volume: 1,
			Clips: []model.Clip{{ID: "clip-1", AssetID: "asset-v1", StartNS: 0, SourceOutNS: 2e9, Volume: 1, Enabled: true}},
		}},
	}
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)
	a.page.Set(pageProjects)
	waitPreviewPath(t, a, tt, "")

	first := a.previewPath.Peek()
	if first == "" || !strings.HasPrefix(first, a.previewDir) {
		t.Fatalf("preview path = %q, want file under %q", first, a.previewDir)
	}
	if a.playerPath != first {
		t.Fatalf("player source = %q, want %q", a.playerPath, first)
	}
	if a.player.Peek() == nil {
		t.Fatal("single VideoPlayer was not opened on the preview")
	}
	if snap := a.playback.Snapshot(); snap.Mode == playback.ModeTimeline {
		t.Fatalf("dual-player timeline session still active: %+v", snap)
	}
	if len(mux.calls) != 1 {
		t.Fatalf("mux calls = %d, want 1", len(mux.calls))
	}
	if !strings.Contains(mux.calls[0], videoPath) {
		t.Fatalf("mux did not use source video: %q", mux.calls[0])
	}

	// 时间轴编辑必须触发重建，并切到新的预览文件。
	list := append([]project(nil), a.projects.Peek()...)
	list[0].Timeline.Version++
	list[0].Timeline.Tracks[0].Clips[0].StartNS = 500_000_000
	list[0].Timeline.Tracks[0].Clips[0].SourceOutNS = 1_500_000_000
	a.projects.Set(list)
	waitPreviewPath(t, a, tt, first)

	second := a.previewPath.Peek()
	if second == first || a.playerPath != second {
		t.Fatalf("edit did not switch player: first=%q second=%q player=%q", first, second, a.playerPath)
	}
	if len(mux.calls) != 2 {
		t.Fatalf("mux calls after edit = %d, want 2", len(mux.calls))
	}

	a.closePlayer()
	for _, path := range []string{first, second} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("preview file not cleaned after close: %s", path)
		}
	}

	// 切回原声：单个播放器直接打开源视频，不再生成预览。
	a.selectAudioTrack(audioTrackOriginal)
	tt.Frame()
	if a.playerPath != videoPath {
		t.Fatalf("original selection source = %q, want %q", a.playerPath, videoPath)
	}
	if len(mux.calls) != 2 {
		t.Fatalf("mux calls after switching to original = %d, want 2", len(mux.calls))
	}
}

func waitPreviewPath(t *testing.T, a *app, tt *ui.Tester, differentFrom string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
		if p := a.previewPath.Peek(); p != "" && p != differentFrom {
			return
		}
	}
	t.Fatalf("preview was not ready (different from %q); building=%v error=%q job=%d scheduled=%q current=%q",
		differentFrom, a.previewBuilding.Peek(), a.previewError.Peek(), a.previewJob, a.previewIdentity, a.computePreviewIdentity())
}
