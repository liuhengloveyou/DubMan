package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/model"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// writeSilenceWAV 写一个极短的有效 WAV，供 selectedTrackFile 的存在性检查。
func writeSilenceWAV(path string) error {
	var buf bytes.Buffer
	if err := audio.NewSound(24000, 1, make([]float32, 2400)).WriteWAV(&buf); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

// 工作区导出入口：没勾选配音音轨时禁用并提示；勾选后可点；
// 导出中变成进度 + 取消。
func TestWorkspaceExportButton(t *testing.T) {
	a := newApp()
	defer a.Close()
	dir := t.TempDir()
	p := testProject()
	p.VideoPath = filepath.Join(dir, "video.mp4")
	a.projects.Set([]project{p})
	a.openID.Set("p-test")
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()

	// 没有勾选音轨：按钮禁用（提示挂在 tooltip 上，disabled 已覆盖入口状态）。
	if info, ok := tt.AccessNamed("导出视频"); !ok {
		t.Fatalf("workspace lacks the export button: %q", tt.Texts())
	} else if !info.Disabled {
		t.Fatal("export button should be disabled without a selected dub track")
	}

	// 勾选一条音轨（音轨文件真实存在，selectedTrackFile 会 stat）。
	track := filepath.Join(dir, "t1.wav")
	if err := writeSilenceWAV(track); err != nil {
		t.Fatal(err)
	}
	a.update(func(pr *project) {
		pr.AudioTracks = []model.AudioTrack{{ID: "t1", Name: "说话人1-[声音]-1", File: track, SpeakerID: "s1"}}
	})
	a.audioTrackSel.Set("t1")
	tt.Frame()
	if info, ok := tt.AccessNamed("导出视频"); ok && info.Disabled {
		t.Fatal("export button should be enabled with a selected track")
	}

	// 导出中：显示进度与取消。
	a.exportWorking.Set(true)
	a.exportRatio.Set(0.45)
	tt.Frame()
	if !tt.HasText("正在导出 45%") || !tt.HasText("取消") {
		t.Fatalf("exporting state should show progress and cancel: %q", tt.Texts())
	}
}
