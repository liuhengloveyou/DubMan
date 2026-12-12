package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"DubMan/internal/engine"
	"DubMan/internal/media"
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

// 场景：点批量生成前清空旧配音，删除成稿与 .partial 临时残留，状态回到 pending，
// 进度条分子从 N 归零——这正是「重新来过」要保证的。
func TestClearTakesForGenerationResetsAll(t *testing.T) {
	a, _ := mount(t)
	dir := t.TempDir()
	a.userData = dir

	takeDir := filepath.Join(dir, "takes", "p-test")
	if err := os.MkdirAll(takeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldWav := filepath.Join(takeDir, "1-v1.wav")
	oldPartial := filepath.Join(takeDir, "1-v1.wav.partial")
	otherVoice := filepath.Join(takeDir, "1-v0.wav") // 换声音前的旧版本
	for _, path := range []string{oldWav, oldPartial, otherVoice} {
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	p := testProject()
	p.Lines = []line{
		{ID: 1, SpeakerID: "s1", Text: "第一句", Status: takeReady, TakeVoice: "v1", TakePath: oldWav, TakeSig: "sig1", TakeDuration: 2},
		{ID: 2, SpeakerID: "s1", Text: "第二句", Status: takeFailed, TakeError: "上次失败", TakeSig: "sig2"},
	}
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)

	if got := readyCount(a.currentPeek()); got != 1 {
		t.Fatalf("before clear ready = %d, want 1", got)
	}

	a.clearTakesForGeneration(p.ID, 0, "")

	got := a.currentPeek()
	if n := readyCount(got); n != 0 {
		t.Fatalf("after clear ready = %d, want 0 (progress must restart)", n)
	}
	for i, ln := range got.Lines {
		if ln.Status != takePending || ln.TakePath != "" || ln.TakeSig != "" || ln.TakeError != "" || ln.TakeVoice != "" || ln.TakeDuration != 0 {
			t.Errorf("line %d not reset: %+v", i, ln)
		}
	}
	for _, path := range []string{oldWav, oldPartial, otherVoice} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("old temp file not removed: %s (err=%v)", path, err)
		}
	}
}

// 场景：只清本轮范围内的句子（单句重新生成 / 按角色生成），范围外的旧结果保留。
func TestClearTakesForGenerationScope(t *testing.T) {
	a, _ := mount(t)
	dir := t.TempDir()
	a.userData = dir
	p := testProject()
	p.Lines = []line{
		{ID: 1, SpeakerID: "s1", Text: "第一句", Status: takeReady, TakeSig: "sig1", TakeDuration: 2},
		{ID: 2, SpeakerID: "s1", Text: "第二句", Status: takeReady, TakeSig: "sig2", TakeDuration: 3},
		{ID: 3, SpeakerID: "s2", Text: "第三句", Status: takeReady, TakeSig: "sig3", TakeDuration: 1},
	}
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)

	// 只重新生成第 2 句。
	a.clearTakesForGeneration(p.ID, 2, "")
	got := a.currentPeek()
	if got.Lines[0].Status != takeReady {
		t.Fatal("line 1 outside scope should stay ready")
	}
	if got.Lines[1].Status != takePending || got.Lines[1].TakeSig != "" {
		t.Fatal("line 2 in scope should be reset")
	}
	if got.Lines[2].Status != takeReady {
		t.Fatal("line 3 outside scope should stay ready")
	}
}

// 场景：按说话人清空，只重置该角色的句子。
func TestClearTakesForGenerationBySpeaker(t *testing.T) {
	a, _ := mount(t)
	a.userData = t.TempDir()
	p := testProject()
	p.Lines = []line{
		{ID: 1, SpeakerID: "s1", Text: "一", Status: takeReady, TakeSig: "a"},
		{ID: 2, SpeakerID: "s2", Text: "二", Status: takeReady, TakeSig: "b"},
	}
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)

	a.clearTakesForGeneration(p.ID, 0, "s2")
	got := a.currentPeek()
	if got.Lines[0].Status != takeReady || got.Lines[0].TakeSig != "a" {
		t.Fatal("s1 line should be untouched")
	}
	if got.Lines[1].Status != takePending || got.Lines[1].TakeSig != "" {
		t.Fatal("s2 line should be reset")
	}
}

// 端到端：一句已经"已生成"且带旧文件，点生成后必须重新调用引擎（不复用），
// 旧 take 文件被清掉，最终重新生成出有效音频并回到 ready。
func TestRegenerationDeletesOldTakeAndRecallsEngine(t *testing.T) {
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
	// 预置一句"已生成"，带 SIG 和旧文件。
	oldTake := filepath.Join(dir, "takes", "p-test", "1-v1.wav")
	if err := os.MkdirAll(filepath.Dir(oldTake), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldTake, []byte("STALE"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.Speakers[0].VoiceID = "v1"
	p.Lines[0].Status = takeReady
	p.Lines[0].TakeVoice = "v1"
	p.Lines[0].TakePath = oldTake
	p.Lines[0].TakeSig = "old-sig"
	p.Lines[0].TakeDuration = 1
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
		if ln.Status == takeReady && ln.TakeSig != "old-sig" {
			data, err := os.ReadFile(ln.TakePath)
			if err != nil {
				t.Fatal(err)
			}
			if err := media.ValidateWAV(data); err != nil {
				t.Fatalf("regenerated take invalid: %v", err)
			}
			if string(data) == "STALE" {
				t.Fatal("take file still holds stale content")
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("generation did not finish with fresh ready take")
}
