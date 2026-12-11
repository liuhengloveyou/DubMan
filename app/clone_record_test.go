package app

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"DubMan/internal/media"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

type fakeRecorder struct {
	path      string
	recording bool
	wav       []byte
}

func (f *fakeRecorder) Start(path string) error {
	f.path = path
	f.recording = true
	return os.WriteFile(path, f.wav, 0o600)
}

func (f *fakeRecorder) Stop() error {
	f.recording = false
	return nil
}

func (f *fakeRecorder) Level() float64 { return 0.4 }

func (f *fakeRecorder) Recording() bool { return f.recording }

func fakeRecordWAV(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := audio.NewSound(16000, 1, []float32{0, 0.2, 0.5, 0.2, 0, -0.2, -0.5, -0.2}).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCloneDialogRecordsReadTextAsSample(t *testing.T) {
	a := newApp()
	a.userData = t.TempDir()
	a.media = media.New()
	rec := &fakeRecorder{wav: fakeRecordWAV(t)}
	a.recorder = rec
	tt := ui.NewTester(a.view, 1240, 800)
	a.startClone("")
	tt.Frame()
	for _, want := range []string{"上传文件", "朗读录音", "上传音频或视频样本"} {
		if !tt.HasText(want) {
			t.Fatalf("clone dialog lacks %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("朗读录音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"请朗读下面这段文字", "开始录音"} {
		if !tt.HasText(want) {
			t.Fatalf("record panel lacks %q: %q", want, tt.Texts())
		}
	}
	if got := a.cloneRecordText.Peek(); got != cloneRecordPrompt {
		t.Fatalf("read prompt = %q", got)
	}
	if err := tt.Click("开始录音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !rec.recording || rec.path == "" {
		t.Fatalf("recorder was not started: %+v", rec)
	}
	if !tt.HasText("停止录音") {
		t.Fatalf("recording panel lacks stop button: %q", tt.Texts())
	}
	if err := tt.Click("停止录音"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && a.samplePath.Peek() == ""; i++ {
		tt.Frame()
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	if a.samplePath.Peek() == "" {
		t.Fatalf("recorded sample was not saved: %q", a.recordError.Peek())
	}
	if rec.recording {
		t.Fatal("recorder should be stopped")
	}
	if got := a.cloneSampleText.Peek(); got != cloneRecordPrompt {
		t.Fatalf("read text was not used as sample text: %q", got)
	}
	if got := a.cloneSample.Peek(); got != "麦克风录音" {
		t.Fatalf("sample label = %q", got)
	}
	if !strings.Contains(a.sampleInfo.Peek(), "麦克风录音") {
		t.Fatalf("sample info = %q", a.sampleInfo.Peek())
	}
	data, err := os.ReadFile(a.samplePath.Peek())
	if err != nil {
		t.Fatal(err)
	}
	if err := media.ValidateWAV(data); err != nil {
		t.Fatalf("recorded sample is not a valid WAV: %v", err)
	}
	// 录音本身就是 WAV，直接作为样本使用，不再转码，原录音文件保留。
	if a.samplePath.Peek() != rec.path || !a.sampleSourceOwned {
		t.Fatalf("raw recording should be reused as sample, got %q owned=%v", a.samplePath.Peek(), a.sampleSourceOwned)
	}
	tt.Frame()
	if !tt.HasText("重新录音") {
		t.Fatalf("sample panel lacks re-record action: %q", tt.Texts())
	}
	if err := tt.Click("重新录音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.samplePath.Peek() != "" || !tt.HasText("请朗读下面这段文字") {
		t.Fatal("重新录音 should clear the sample and return to the record panel")
	}
	a.closeClone()
}

func TestCloneDialogWithoutRecorderSuggestsUpload(t *testing.T) {
	a := newApp()
	a.recorder = nil
	tt := ui.NewTester(a.view, 1240, 800)
	a.startClone("")
	tt.Frame()
	_ = tt.Click("朗读录音")
	if a.cloneMode.Peek() != cloneByUpload {
		t.Fatal("朗读录音 should be disabled without a recorder")
	}
	if !tt.HasText("麦克风不可用") || !tt.HasText("上传音频或视频样本") {
		t.Fatalf("upload panel should stay available: %q", tt.Texts())
	}
}
