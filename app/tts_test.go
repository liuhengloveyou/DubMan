package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/media"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func TestTTSPageShowsEmptyGuide(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(3)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	for _, want := range []string{"文本转语音", "朗读文本", "文本语言", "声音库", "声音库是空的", "生成语音", "选择模型"} {
		if !tt.HasText(want) {
			t.Errorf("TTS page lacks %q: %q", want, tt.Texts())
		}
	}
}

func TestModelDialogOpensFromTTSPage(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(3)
	tt.Frame()
	if err := tt.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.modelDialogOpen.Peek() {
		t.Fatal("选择模型 should open a dialog")
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("model dialog has untracked signal reads: %v", untracked)
	}
	for _, want := range []string{
		"语音模型", "CosyVoice3 Q8_0", "Qwen3-TTS 1.7B Base Q8_0", "IndexTTS2.5 Q8_0",
		"Fish Audio S2 Pro Q8_0", "FireRedTTS3 Base Q8_0", "VoxCPM2 Q8_0", "Ming 3.0 TTS 0.5B Q8_0",
		"模型与用途", "下载大小", "操作", "下载此模型", "选择并下载",
		"带「改音色」标签的是视频改音色模型；其余用于转语音。",
	} {
		if !tt.HasText(want) {
			t.Errorf("model dialog lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("建议GPU内存") {
		t.Error("compact model dialog should hide the GPU memory column")
	}
	if a.page.Peek() != 3 {
		t.Fatalf("model dialog should not navigate away, page = %d", a.page.Peek())
	}
	if err := tt.Click("体积较小，适合配置有限的电脑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.modelID.Peek(); got != "ming_3_0_tts_0_5b_q8_0" {
		t.Fatalf("model chosen in dialog was not selected: %q", got)
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.modelDialogOpen.Peek() {
		t.Fatal("完成 should close the model dialog")
	}
}

func TestTTSDefaultsToProductIntroAndVoiceLanguage(t *testing.T) {
	a := newApp()
	if a.ttsText.Peek() != ttsDefaultText {
		t.Errorf("朗读框应预填产品介绍，实际为 %q", a.ttsText.Peek())
	}
	a.voices.Set([]voice{{ID: "v1", Name: "英语旁白", Lang: "英语", Color: 0}})
	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(3)
	tt.Frame()
	if got := a.ttsLanguage(); got != "英语" {
		t.Errorf("文本语言应跟随声音样本，实际 %q", got)
	}
	if !tt.HasText("英语") {
		t.Errorf("页面未显示跟随的语言: %q", tt.Texts())
	}
}

func TestTTSPageListsVoicesAndDefaultsToFirst(t *testing.T) {
	a := newApp()
	a.voices.Set([]voice{
		{ID: "v1", Name: "温和女声", Desc: "适合旁白", Lang: "中文", Color: 0},
		{ID: "v2", Name: "沉稳男声", Desc: "适合解说", Lang: "英语", Color: 1},
	})
	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(3)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	for _, want := range []string{"温和女声", "沉稳男声", "已选用", "试听样本"} {
		if !tt.HasText(want) {
			t.Errorf("TTS page lacks %q: %q", want, tt.Texts())
		}
	}
	if got := a.ttsVoiceID.Peek(); got != "v1" {
		t.Fatalf("first voice should be selected by default, got %q", got)
	}
}

func TestTTSGeneratesRealWAVFromChosenVoice(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, []float32{0, 0.4, 0.8, 0.4, 0, -0.4, -0.8, -0.4}).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	modelPath := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model fixture"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	a.userData = dir
	a.media = media.New()
	a.engine = &fakeEngine{wav: wav.Bytes(), requests: make(chan engine.Synthesis, 1)}
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	a.voices.Set([]voice{{ID: "v1", Name: "测试声音", Desc: "用于测试", Lang: "英语", Color: 0, SamplePath: refPath, SampleText: "Hello."}})
	a.ttsText.Set("你好，世界。")

	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(3)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	if err := tt.Click("生成语音"); err != nil {
		t.Fatal(err)
	}

	var got engine.Synthesis
	select {
	case got = <-a.engine.(*fakeEngine).requests:
	case <-time.After(3 * time.Second):
		t.Fatal("engine.Synthesize was not called")
	}
	if got.Text != "你好，世界。" || got.Language != "en" {
		t.Errorf("unexpected synthesis request: %+v", got)
	}
	if got.ReferencePath != refPath || got.ReferenceText != "Hello." {
		t.Errorf("voice sample was not used: %+v", got)
	}

	var path string
	for i := 0; i < 200 && path == ""; i++ {
		tt.Frame()
		path = a.ttsResultPath.Peek()
		if path == "" {
			runtime.Gosched()
		}
	}
	if path == "" {
		t.Fatalf("no TTS result produced, error=%q", a.ttsError.Peek())
	}
	if !strings.HasPrefix(path, filepath.Join(dir, "tts")+string(os.PathSeparator)) {
		t.Fatalf("result saved outside user data: %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := media.ValidateWAV(data); err != nil {
		t.Fatalf("result is not a valid WAV: %v", err)
	}
	a.Close()
}
