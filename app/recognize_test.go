package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/transcribe"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func TestApplyRecognitionReplacesLinesAndKeepsVoices(t *testing.T) {
	a := newApp()
	defer a.Close()
	proj := testProject()
	proj.Duration = 30
	proj.Speakers[0].VoiceID = "v1"
	a.projects.Set([]project{proj})

	a.applyRecognition("p-test", transcribe.Result{
		Speakers: []string{"speaker_0", "speaker_1"},
		Lines: []transcribe.Line{
			{Speaker: 0, Text: "第一句", Start: 0, End: 1.5},
			{Speaker: 1, Text: "第二句", Start: 2, End: 3.2},
		},
	})

	got, ok := findProject(a.projects.Peek(), "p-test")
	if !ok {
		t.Fatal("project missing")
	}
	if len(got.Speakers) != 2 {
		t.Fatalf("speakers = %#v", got.Speakers)
	}
	if got.Speakers[0].ID != "s1" || got.Speakers[0].Name != "测试说话人" || got.Speakers[0].VoiceID != "v1" {
		t.Fatalf("existing speaker not preserved: %#v", got.Speakers[0])
	}
	if got.Speakers[1].ID != "s2" || got.Speakers[1].Name != "说话人2" {
		t.Fatalf("new speaker = %#v", got.Speakers[1])
	}
	if len(got.Lines) != 2 {
		t.Fatalf("lines = %#v", got.Lines)
	}
	if got.Lines[0].Text != "第一句" || got.Lines[0].SpeakerID != "s1" || got.Lines[0].Status != takePending {
		t.Fatalf("line 0 = %#v", got.Lines[0])
	}
	if got.Lines[1].Text != "第二句" || got.Lines[1].SpeakerID != "s2" || got.Lines[1].End != 3.2 {
		t.Fatalf("line 1 = %#v", got.Lines[1])
	}
}

func TestRecognizeWithoutModelShowsDownloadGuidance(t *testing.T) {
	a := newApp()
	defer a.Close()
	proj := testProject()
	proj.VideoPath = "/tmp/test.mp4"
	proj.Speakers = nil
	proj.Lines = nil
	a.projects.Set([]project{proj})
	a.openID.Set("p-test")

	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("自动识别台词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("需要先下载识别模型") {
		t.Fatalf("dialog missing model guidance: %q", tt.Texts())
	}
	if !tt.HasText("下载模型并识别") {
		t.Fatalf("dialog missing download action: %q", tt.Texts())
	}
}

func TestRecognizeWithExistingLinesWarnsBeforeReplacing(t *testing.T) {
	a := newApp()
	defer a.Close()
	proj := testProject()
	proj.VideoPath = "/tmp/test.mp4"
	a.projects.Set([]project{proj})
	a.asrModelID.Set("moss_transcribe_diarize_q8_0")
	a.modelAvailableIDs.Set([]string{"moss_transcribe_diarize_q8_0"})
	a.openID.Set("p-test")

	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("自动分析"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("会替换当前台词") {
		t.Fatalf("dialog missing replace warning: %q", tt.Texts())
	}
	if !tt.HasText("重新识别") {
		t.Fatalf("dialog should offer re-recognition: %q", tt.Texts())
	}
}

func TestRecognizeDialogShowsDownloadProgress(t *testing.T) {
	a := newApp()
	defer a.Close()
	proj := testProject()
	proj.VideoPath = "/tmp/test.mp4"
	proj.Speakers = nil
	proj.Lines = nil
	a.projects.Set([]project{proj})
	a.openID.Set("p-test")
	a.asrModelID.Set("moss_transcribe_diarize_q8_0")
	// 模拟下载进行中：进度信号有值、模型未入库。
	a.downloadModelID.Set("moss_transcribe_diarize_q8_0")
	a.modelProgress.Set("10.0 MB / 1.13 GB · 2 MB/秒 · 0%")
	a.modelProgressRatio.Set(0.01)

	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	a.recognizeOpen.Set(true)
	tt.Frame()

	// 下载中：弹窗显示下载进度与主按钮状态，不再停留在缺模型引导。
	if !tt.HasText("10.0 MB / 1.13 GB") {
		t.Fatalf("dialog lacks download progress: %q", tt.Texts())
	}
	if tt.HasText("需要先下载识别模型") {
		t.Fatalf("download state still shows missing-model guidance: %q", tt.Texts())
	}
	if !tt.HasText("正在下载…") {
		t.Fatalf("primary button should show downloading state: %q", tt.Texts())
	}
}

func TestStartRecognitionFillsProjectFromEngine(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "clip.wav")
	if err := os.WriteFile(video, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	defer a.Close()
	a.media = media.New()
	fake := &fakeEngine{transcript: engine.Transcript{
		Text: "你好。再见。",
		Segments: []engine.TranscriptSegment{
			{Start: 0, End: 0.5, Text: "你好。"},
			{Start: 0.6, End: 1, Text: "再见。"},
		},
		Turns: []engine.TranscriptTurn{
			{Start: 0, End: 0.5, SpeakerID: "speaker_0", Text: "你好。"},
			{Start: 0.6, End: 1, SpeakerID: "speaker_1", Text: "再见。"},
		},
	}}
	a.engine = fake
	a.asrModelID.Set("moss_transcribe_diarize_q8_0")
	a.modelAvailableIDs.Set([]string{"moss_transcribe_diarize_q8_0"})
	a.projects.Set([]project{{
		ID: "p-test", Name: "测试项目", Video: "clip.wav", VideoPath: video, Duration: 1,
		Speakers: []speaker{}, Lines: []line{},
	}})
	a.openID.Set("p-test")

	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("自动识别台词"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.recognizing.Peek() && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if a.recognizing.Peek() {
		t.Fatal("recognition did not finish")
	}
	if a.recognizeOpen.Peek() {
		t.Fatalf("dialog should close after success; error = %q", a.recognizeError.Peek())
	}
	got, _ := findProject(a.projects.Peek(), "p-test")
	if len(got.Speakers) != 2 {
		t.Fatalf("speakers = %#v", got.Speakers)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("lines = %#v", got.Lines)
	}
	if got.Lines[0].Text != "你好。" || got.Lines[1].Text != "再见。" {
		t.Fatalf("line text = %#v", got.Lines)
	}
	if got.Lines[0].SpeakerID != got.Speakers[0].ID || got.Lines[1].SpeakerID != got.Speakers[1].ID {
		t.Fatalf("speaker assignment = %#v / %#v", got.Lines, got.Speakers)
	}
}

func TestRecognitionAudioSourcePrefersDefaultAndMapsStreamStart(t *testing.T) {
	p := project{
		Timebase: model.MediaTimebase{
			OriginNS:      500_000_000,
			AudioAssetIDs: []string{"audio-1", "audio-2"},
		},
		Assets: []model.Asset{
			{ID: "audio-1", Type: model.AssetAudio, Stream: model.StreamInfo{Index: 1, StartTimeNS: 0}},
			{ID: "audio-2", Type: model.AssetAudio, Stream: model.StreamInfo{Index: 4, StartTimeNS: 1_250_000_000, Default: true}},
		},
	}
	index, offset, ok := recognitionAudioSource(p, "")
	if !ok || index != 4 || offset != 750_000_000 {
		t.Fatalf("selected stream = %d, offset = %d, ok = %v", index, offset, ok)
	}
}

func TestRecognitionAudioSourceFallsBackToFirstImportedStream(t *testing.T) {
	p := project{
		Timebase: model.MediaTimebase{OriginNS: 200_000_000, AudioAssetIDs: []string{"audio-1", "audio-2"}},
		Assets: []model.Asset{
			{ID: "audio-1", Type: model.AssetAudio, Stream: model.StreamInfo{Index: 2, StartTimeNS: 500_000_000}},
			{ID: "audio-2", Type: model.AssetAudio, Stream: model.StreamInfo{Index: 5, StartTimeNS: 0}},
		},
	}
	index, offset, ok := recognitionAudioSource(p, "")
	if !ok || index != 2 || offset != 300_000_000 {
		t.Fatalf("selected stream = %d, offset = %d, ok = %v", index, offset, ok)
	}
}
