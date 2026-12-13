package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/playback"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func TestCloneWizardGeneratesARealPreviewFromReference(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000*3)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	modelPath, refPath := filepath.Join(dir, "model.gguf"), filepath.Join(dir, "reference.wav")
	if err := os.WriteFile(modelPath, []byte("model fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.Close()
	configureHeadlessAudition(a)
	a.userData = dir
	a.media = media.New()
	a.engine = &fakeEngine{wav: wav.Bytes(), requests: make(chan engine.Synthesis, 1)}
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	a.samplePath.Set(refPath)
	a.cloneSample.Set("reference.wav")
	a.cloneName.Set("测试声音")
	a.cloneStep.Set(1)
	a.cloneOpen.Set(true)
	a.cloneLang.Set("英语")
	a.cloneSampleText.Set("Reference sentence.")
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("生成试听"); err != nil {
		t.Fatal(err)
	}
	var request engine.Synthesis
	received := false
	for i := 0; i < 1000; i++ {
		select {
		case request = <-a.engine.(*fakeEngine).requests:
			received = true
		default:
		}
		if received {
			break
		}
		tt.Frame()
		runtime.Gosched()
	}
	if !received {
		t.Fatal("clone preview did not invoke the engine")
	}
	// 参考样本按需生成一次：可能是原始示例文件，也可能是限时转出的短 WAV。
	if request.ReferencePath == "" || request.ReferenceText != "Reference sentence." ||
		request.Language != "en" || request.Text == "" {
		t.Fatalf("unexpected clone preview request: %#v", request)
	}
	if data, err := os.ReadFile(request.ReferencePath); err != nil {
		t.Fatal(err)
	} else if err := media.ValidateWAV(data); err != nil {
		t.Fatalf("generated reference is not a valid WAV: %v", err)
	}
	if a.sampleRefPath == "" {
		t.Fatal("reference WAV should be cached for reuse")
	}
	for i := 0; i < 1000; i++ {
		tt.Frame()
		if path := a.cloneResultPath.Peek(); path != "" {
			if snap := a.audition.Snapshot(); snap.Mode != playback.ModeAudioPreview || snap.State != playback.StatePlaying || a.audioPlayingLabel.Peek() != "克隆试听" {
				t.Fatalf("clone preview did not auto-play: snapshot=%#v label=%q", snap, a.audioPlayingLabel.Peek())
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := media.ValidateWAV(data); err != nil {
				t.Fatalf("clone preview is invalid: %v", err)
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("clone preview was not saved")
}
