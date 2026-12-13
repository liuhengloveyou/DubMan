package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/store"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// readyCount 统计某项目里已生成的句子数，等价于顶部进度条的分子。
func readyCount(p project) int {
	n := 0
	for _, ln := range p.Lines {
		if ln.Status == takeReady {
			n++
		}
	}
	return n
}

// 端到端：一句已经"已生成"且带旧文件，点生成后必须重新调用引擎（不复用），
// 旧 take 文件被清掉，最终重新生成出有效音频并回到 ready。
func TestRegenerationKeepsOldTakeAndAddsNewTake(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	modelPath := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(modelPath, []byte("model fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	defer a.Close()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.store = st
	a.userData = dir
	a.media = media.New()
	fake := &fakeEngine{wav: wav.Bytes(), requests: make(chan engine.Synthesis, 4)}
	a.engine = fake
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	a.voices.Set([]voice{{ID: "v1", Name: "本地样本", Lang: "中文", SamplePath: refPath}})

	p := testProject()
	// 预置一个历史文件；新生成必须使用独立路径，不能覆盖它。
	oldTake := filepath.Join(dir, "takes", "p-test", "1-v1.wav")
	if err := os.MkdirAll(filepath.Dir(oldTake), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldTake, []byte("STALE"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.Speakers[0].VoiceID = "v1"
	p.Lines[0].Status = takeReady
	p.Lines[0].Takes = []model.Take{{ID: "take-old", VoiceID: "v1", ModelID: "test-model", Path: oldTake, Signature: "old-sig", Text: p.Lines[0].Text, Duration: 1, Status: model.TakeReady}}
	p.Lines[0].ActiveTakeID = "take-old"
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)
	a.page.Set(pageProjects)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	// 与真实交互一致：进入项目 → 选中台词 → 切到角色标签 → 点生成按钮。
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("台词 1：这是一句测试台词。"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("测试说话人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("生成 1 句台词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 等假引擎被调用：若复用了旧结果，这里收不到请求。
	received := false
	for i := 0; i < 2000; i++ {
		select {
		case <-fake.requests:
			received = true
		default:
		}
		if received {
			break
		}
		runtime.Gosched()
	}
	if !received {
		t.Fatal("engine was not called — old take was reused instead of regenerating")
	}

	// 等生成完成，校验最终状态与新文件。
	for i := 0; i < 2000; i++ {
		tt.Frame()
		ln, _ := a.currentPeek().LineByID(1)
		active, hasActive := ln.ActiveTake()
		if ln.Status == takeReady && hasActive && active.Signature != "old-sig" {
			if _, err := os.Stat(oldTake); err != nil { t.Fatalf("previous take file was removed: %v", err) }
			if len(ln.Takes) != 2 || ln.ActiveTakeID == "take-old" { t.Fatalf("new take was not recorded: %+v", ln) }
			data, err := os.ReadFile(active.Path)
			if err != nil {
				t.Fatal(err)
			}
			if err := media.ValidateWAV(data); err != nil {
				t.Fatalf("regenerated take invalid: %v", err)
			}
			if string(data) == "STALE" {
				t.Fatal("active take points at the previous file")
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("generation did not finish with fresh ready take")
}
