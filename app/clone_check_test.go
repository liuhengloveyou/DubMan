package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/media"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func TestTextMatchesReference(t *testing.T) {
	cases := []struct {
		user, got string
		want      bool
	}{
		{"大家好，欢迎来到我的频道。", "大家好，欢迎来到我的频道。", true},
		{"大家好 欢迎来到我的频道", "大家好，欢迎来到我的频道。", true}, // 只差标点空白
		{"大家好，欢迎来到我的频道。", "大家好，欢迎来到我的频道。后面多了些内容。", true},
		{"今天天气不错", "完全不同的另一句话", false},
		{"", "识别结果", false},
	}
	for _, c := range cases {
		if got := textMatchesReference(c.user, c.got); got != c.want {
			t.Errorf("textMatchesReference(%q, %q) = %v, want %v", c.user, c.got, got, c.want)
		}
	}
}

// TestCloneWizardVerifiesSampleText：保存前用识别结果校验样本台词，
// 对不上时拦住并允许一键替换；换成识别结果后能保存成功。
func TestCloneWizardVerifiesSampleText(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	modelPath := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(modelPath, []byte("m"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	defer a.Close()
	a.userData = dir
	a.media = media.New()
	a.engine = &fakeEngine{wav: []byte("RIFFxxxx"), transcript: engine.Transcript{Text: "大家好，欢迎来到我的频道。"}}
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	// 识别模型可用：保存前校验才会真正执行。
	a.asrModelID.Set("moss_transcribe_diarize_q8_0")
	a.modelAvailableIDs.Set([]string{"moss_transcribe_diarize_q8_0"})

	a.samplePath.Set(refPath)
	a.sampleRefPath = refPath // 跳过转码，直接用现成样本
	a.cloneSample.Set("reference.wav")
	a.cloneStep.Set(1)
	a.cloneOpen.Set(true)
	a.cloneName.Set("校验声音")
	// 故意填一句和音频对不上的台词。
	a.cloneSampleText.Set("完全不一样的另一句话")
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()

	if err := tt.Click("保存到声音库"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for a.cloneCheckRunning.Peek() && time.Now().Before(deadline) {
		tt.Frame()
	}
	tt.Frame()
	if len(a.voices.Peek()) != 0 {
		t.Fatalf("mismatched text should block saving: %#v", a.voices.Peek())
	}
	if !tt.HasText("用识别结果") || !tt.HasText("对不上") {
		t.Fatalf("missing mismatch guidance: %q", tt.Texts())
	}

	if err := tt.Click("用识别结果"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cloneSampleText.Peek() != "大家好，欢迎来到我的频道。" {
		t.Fatalf("adopt did not fill the recognized text: %q", a.cloneSampleText.Peek())
	}
	if err := tt.Click("保存到声音库"); err != nil {
		t.Fatal(err)
	}
	for a.cloneCheckRunning.Peek() {
		tt.Frame()
	}
	tt.Frame()
	if len(a.voices.Peek()) != 1 {
		t.Fatalf("voice still not saved after adopting: %#v", a.voices.Peek())
	}
}
