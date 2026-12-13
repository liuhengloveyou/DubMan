package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/playback"
	"DubMan/internal/store"
	"DubMan/player"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// testAuditionEngine is a deterministic engine seam for UI tests. Playback
// package tests cover the real libmpv backend; app tests should not depend on
// native audio devices or a desktop rendering context.
type testAuditionEngine struct {
	state player.State
	position time.Duration
	duration time.Duration
}

func (e *testAuditionEngine) Open(string, ...player.OpenOptions) error { e.state = player.StatePaused; return nil }
func (e *testAuditionEngine) Play() error { e.state = player.StatePlaying; return nil }
func (e *testAuditionEngine) Pause() error { e.state = player.StatePaused; return nil }
func (e *testAuditionEngine) Stop() error { e.state = player.StateIdle; return nil }
func (e *testAuditionEngine) Seek(position time.Duration) error { e.position = position; return nil }
func (e *testAuditionEngine) SetVolume(float64) error { return nil }
func (e *testAuditionEngine) SetMuted(bool) error { return nil }
func (e *testAuditionEngine) SetSpeed(float64) error { return nil }
func (e *testAuditionEngine) Snapshot() player.Snapshot {
	return player.Snapshot{State: e.state, Position: e.position, Duration: e.duration}
}
func (e *testAuditionEngine) AudioTracks() []player.Track { return nil }
func (e *testAuditionEngine) AddAudioFile(string) error { return nil }
func (e *testAuditionEngine) RemoveAudioTrack(int64) error { return nil }
func (e *testAuditionEngine) SelectAudioTrack(int64) error { return nil }
func (e *testAuditionEngine) DisableAudioTrack() error { return nil }
func (e *testAuditionEngine) Close() error { e.state = player.StateIdle; return nil }

// configureHeadlessAudition injects the deterministic engine seam.
func configureHeadlessAudition(a *app) {
	a.audition = playback.New(func() playback.Backend {
		return playback.NewPlayerBackendWithFactory(func(player.Options) (playback.PlayerEngine, error) {
			return &testAuditionEngine{}, nil
		})
	})
}

func mount(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newApp()
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	return a, tt
}

func testProject() project {
	speakers := []speaker{{ID: "s1", Name: "测试说话人"}}
	return project{
		ID: "p-test", Name: "测试项目", Video: "test.mp4", Duration: 12,
		Speakers: speakers,
		Lines:    []line{{ID: 1, SpeakerID: "s1", Text: "这是一句测试台词。", Start: 1, End: 3, Status: takePending}},
	}
}

func mountWithProject(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newApp()
	a.projects.Set([]project{testProject()})
	a.page.Set(pageProjects)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	return a, tt
}

func TestEmptyProjectsPage(t *testing.T) {
	a, tt := mount(t)
	a.page.Set(pageProjects)
	tt.Frame()
	for _, want := range []string{"项目", "导入视频", "0 个项目", "从一段视频开始配音"} {
		if !tt.HasText(want) {
			t.Errorf("empty projects page lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("示例项目") {
		t.Fatal("empty installation displays sample projects")
	}
}

func TestProjectsAndWorkspaceRender(t *testing.T) {
	a, tt := mountWithProject(t)
	for _, want := range []string{"项目", "最近项目", "导入视频", "测试项目"} {
		if !tt.HasText(want) {
			t.Errorf("projects page lacks %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.openID.Peek() != "p-test" {
		t.Fatalf("opened project = %q", a.openID.Peek())
	}
	for _, want := range []string{"台词与角色", "时间线", "添加台词", "测试说话人"} {
		if !tt.HasText(want) {
			t.Errorf("workspace lacks %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("台词 1：这是一句测试台词。"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("台词内容") {
		t.Fatalf("script row lacks dialogue text editor: %q", tt.Texts())
	}
	if !tt.HasText("开始") || !tt.HasText("结束") {
		t.Fatalf("dialogue panel lacks vertically stacked editable target time fields: %q", tt.Texts())
	}
	startRect, hasStart := tt.Find("开始")
	endRect, hasEnd := tt.Find("结束")
	if !hasStart || !hasEnd || endRect.Y <= startRect.Y {
		t.Fatalf("target start/end inputs must be stacked vertically: start=%v (%v), end=%v (%v)", startRect, hasStart, endRect, hasEnd)
	}
	if !tt.HasText("原始台词") {
		t.Fatalf("timeline lacks original dialogue reference lane: %q", tt.Texts())
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("workspace has untracked signal reads: %v", untracked)
	}
}

func TestFirstRunGuideAppearsAndDismisses(t *testing.T) {
	a, tt := mount(t)
	for _, want := range []string{"第一次使用？三步开始本地配音", "去克隆", "去下载", "转语音"} {
		if !tt.HasText(want) {
			t.Errorf("first-run guide lacks %q: %q", want, tt.Texts())
		}
	}
	a.voices.Set([]voice{{ID: "v1", Name: "本地样本"}})
	tt.Frame()
	if tt.HasText("第一次使用？三步开始本地配音") {
		t.Error("first-run guide should disappear once a voice exists")
	}
}

func TestAppStartsWithoutProjectsOrVoices(t *testing.T) {
	a := newApp()
	if len(a.projects.Peek()) != 0 || len(a.voices.Peek()) != 0 {
		t.Fatalf("new app has preloaded projects or voices: %d projects, %d voices", len(a.projects.Peek()), len(a.voices.Peek()))
	}
}

func TestManualLineCreation(t *testing.T) {
	a, tt := mountWithProject(t)
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	before := len(a.currentPeek().Lines)
	// 每行句尾的「+」在后面插入一句台词。
	if err := tt.Click("在后面插入一句"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.currentPeek().Lines); got != before+1 {
		t.Fatalf("line count = %d, want %d", got, before+1)
	}
	ln, _ := a.currentPeek().LineByID(before + 1)
	if ln.Status != takePending || ln.Text != "" || len(ln.Takes) != 0 || ln.ActiveTakeID != "" {
		t.Fatalf("new line contains invented/generated data: %#v", ln)
	}
}

func TestCloneWizardRequiresUploadedSample(t *testing.T) {
	_, tt := mount(t)
	if err := tt.Click("声音库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("克隆新声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("上传音频或视频样本") {
		t.Fatalf("clone wizard missing upload step: %q", tt.Texts())
	}
	if tt.HasText("用示例样本") {
		t.Fatal("clone wizard exposes a fabricated sample")
	}
	if info, ok := tt.AccessNamed("下一步"); ok && !info.Disabled {
		t.Fatal("clone wizard allows continuing without a sample")
	}
}

func TestCloneWizardIsModal(t *testing.T) {
	a, tt := mount(t)
	if err := tt.Click("声音库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("克隆新声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.cloneOpen.Peek() || !tt.HasText("上传音频或视频样本") {
		t.Fatalf("clone wizard did not open: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: 60, Y: 60})
	tt.Frame()
	if !a.cloneOpen.Peek() || !tt.HasText("上传音频或视频样本") {
		t.Fatalf("a press outside closed the modal clone wizard: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.cloneOpen.Peek() || !tt.HasText("上传音频或视频样本") {
		t.Fatalf("Escape closed the modal clone wizard")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10 && (a.cloneOpen.Peek() || tt.HasText("上传音频或视频样本")); i++ {
		tt.Frame()
	}
	if a.cloneOpen.Peek() {
		t.Fatal("the wizard's own cancel button did not close it")
	}
}

func TestCloneWizardTwoStepsSavesVoice(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "reference.wav")
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.Close()
	a.userData = dir
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("声音库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("克隆新声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("3 · 保存") {
		t.Fatalf("clone wizard still shows a separate save step: %q", tt.Texts())
	}
	a.samplePath.Set(refPath)
	a.cloneSample.Set("reference.wav")
	a.samplePeaks.Set([]model.Peak{{Min: 0.2, Max: 0.8}})
	tt.Frame()
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("给声音起个名字") || !tt.HasText("生成试听") {
		t.Fatalf("second step lacks the form and preview: %q", tt.Texts())
	}
	if info, ok := tt.AccessNamed("保存到声音库"); !ok || !info.Disabled {
		t.Fatal("saving is enabled without a name")
	}
	if !tt.HasText("请先给声音起个名字") {
		t.Fatalf("empty name lacks an inline hint: %q", tt.Texts())
	}
	a.cloneName.Set("测试声音")
	// 默认模型 CosyVoice 需要样本台词；没有它保存会被引导而不是静默成功。
	if info, ok := tt.AccessNamed("保存到声音库"); !ok || !info.Disabled {
		t.Fatal("saving should stay disabled until the required sample text is filled")
	}
	if !tt.HasText("这个模型需要样本台词") {
		t.Fatalf("required sample text lacks an inline notice: %q", tt.Texts())
	}
	a.cloneSampleText.Set("大家好，欢迎来到我的频道。")
	tt.Frame()
	if err := tt.Click("保存到声音库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cloneOpen.Peek() {
		t.Fatal("wizard stayed open after saving")
	}
	list := a.voices.Peek()
	if len(list) != 1 || list[0].Name != "测试声音" {
		t.Fatalf("voice not saved: %#v", list)
	}
	if list[0].Desc != "我的克隆 · 中文" {
		t.Fatalf("default desc = %q", list[0].Desc)
	}
	if len(list[0].Peaks) == 0 {
		t.Fatal("saved voice has no waveform data")
	}
	data, err := os.ReadFile(list[0].SamplePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := media.ValidateWAV(data); err != nil {
		t.Fatalf("saved sample is invalid: %v", err)
	}
}

func TestCloneWizardAssignsToSpeaker(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "reference.wav")
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.Close()
	a.userData = dir
	a.projects.Set([]project{testProject()})
	a.page.Set(pageProjects)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("测试说话人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 克隆新声音的入口在换声音弹层里。
	if err := tt.Click("选择声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("克隆新声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.samplePath.Set(refPath)
	a.cloneSample.Set("reference.wav")
	tt.Frame()
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("保存后立即分配给这位说话人") {
		t.Fatalf("assign checkbox missing: %q", tt.Texts())
	}
	a.cloneName.Set("旁白声音")
	a.cloneLang.Set("粤语")
	a.cloneSampleText.Set("大家好，欢迎来到我的频道。")
	tt.Frame()
	if err := tt.Click("保存到声音库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list := a.voices.Peek()
	if len(list) != 1 {
		t.Fatalf("voice not saved: %#v", list)
	}
	if a.speakerGet("s1").VoiceID != list[0].ID {
		t.Fatalf("voice was not assigned to the speaker: voice %q, speaker %#v", list[0].ID, a.speakerGet("s1"))
	}
}

func TestVoiceDetailEditsAndDeleteConfirm(t *testing.T) {
	a := newApp()
	defer a.Close()
	a.voices.Set([]voice{{ID: "v1", Name: "旧名字", Desc: "我的克隆 · 中文", Lang: "中文"}})
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	v := a.voices.Peek()[0]
	a.voiceDetail.Set(&v)
	tt.Frame()
	for _, want := range []string{"名字", "风格描述", "样本语言", "样本台词", "克隆试听", "删除声音"} {
		if !tt.HasText(want) {
			t.Fatalf("voice detail lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("所有项目里对它的引用会被清除") {
		t.Fatal("delete confirm shows before asking")
	}
	if err := tt.Click("删除声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("所有项目里对它的引用会被清除") {
		t.Fatalf("delete confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.voices.Peek()) != 1 {
		t.Fatal("voice deleted after cancelling the confirm")
	}
	// 再问一次，这次确认删除。
	if err := tt.Click("删除声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("所有项目里对它的引用会被清除") {
		t.Fatal("delete confirm did not reopen")
	}
	if err := tt.Click("删除声音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.voices.Peek()) != 0 {
		t.Fatal("voice was not deleted")
	}
	if a.voiceDetail.Peek() != nil {
		t.Fatal("detail stayed open after delete")
	}
}

func TestVoiceDetailGeneratesClonePreview(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	modelPath, refPath := filepath.Join(dir, "model.gguf"), filepath.Join(dir, "ref.wav")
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
	fake := &fakeEngine{wav: wav.Bytes(), requests: make(chan engine.Synthesis, 1)}
	a.engine = fake
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	a.downloader = download.New(dir)
	a.modelAvailableIDs.Set([]string{"cosyvoice3_q8_0"})
	a.voices.Set([]voice{{ID: "v1", Name: "测试声音", Desc: "我的克隆 · 中文", Lang: "中文", SamplePath: refPath, SampleText: "参考一句话"}})
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	v := a.voices.Peek()[0]
	a.voiceDetail.Set(&v)
	tt.Frame()
	if !tt.HasText("克隆试听") || !tt.HasText("生成试听") {
		t.Fatalf("voice detail lacks the preview block: %q", tt.Texts())
	}
	if err := tt.Click("生成试听"); err != nil {
		t.Fatal(err)
	}
	var request engine.Synthesis
	received := false
	for i := 0; i < 1000; i++ {
		select {
		case request = <-fake.requests:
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
		t.Fatalf("voice preview did not invoke the engine; previewID=%q err=%q model=%q",
			a.voicePreviewID.Peek(), a.voicePreviewErr.Peek(), a.modelName(a.modelID.Peek()))
	}
	if request.ReferencePath != refPath || request.ReferenceText != "参考一句话" || request.Language != "zh" || request.Text == "" {
		t.Fatalf("unexpected voice preview request: %#v", request)
	}
	for i := 0; i < 1000; i++ {
		tt.Frame()
		if path := a.voicePreviewPath.Peek(); path != "" {
			if snap := a.audition.Snapshot(); snap.Mode != playback.ModeAudioPreview || snap.State != playback.StatePlaying || a.audioPlayingLabel.Peek() != "克隆试听" {
				t.Fatalf("voice preview did not auto-play: snapshot=%#v label=%q", snap, a.audioPlayingLabel.Peek())
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := media.ValidateWAV(data); err != nil {
				t.Fatalf("voice preview is invalid: %v", err)
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("voice preview was not saved")
}

func TestVoicesLoadWithEmptyPeaksGetWaveforms(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(dir, "voices", "v1", "ref.wav")
	if err := os.MkdirAll(filepath.Dir(refPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a0, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a0.voices.Set([]voice{{ID: "v1", Name: "旧声音", SamplePath: refPath}})
	a0.persist()
	if err := a0.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got := a.voices.Peek()
		if len(got) == 1 && len(got[0].Peaks) > 0 {
			return
		}
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("voice peaks were not hydrated: %#v", a.voices.Peek())
}

func TestSettingsShowRealEngineAndModelChoices(t *testing.T) {
	_, tt := mount(t)
	if err := tt.Click("应用设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{
		"本地语音引擎", "语音模型", "CosyVoice3", "Qwen3-TTS", "IndexTTS2.5",
		"Fish Audio S2 Pro", "FireRedTTS3", "VoxCPM2", "Ming 3.0",
		"模型与用途", "下载大小", "建议GPU内存", "操作", "下载此模型", "选择并下载",
	} {
		if !tt.HasText(want) {
			t.Errorf("settings lack %q: %q", want, tt.Texts())
		}
	}
}

func TestSettingsModelChoicesAlignWithHeader(t *testing.T) {
	_, tt := mount(t)
	if err := tt.Click("应用设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rect := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("settings lack %q: %q", s, tt.Texts())
		}
		return r
	}
	name, size, memory := rect("CosyVoice3"), rect("2.26 GB"), rect("4 GB")
	action := rect("下载此模型")
	headName, headSize, headMemory, headAction := rect("模型与用途"), rect("下载大小"), rect("建议GPU内存"), rect("操作")
	centerY := func(r ui.Rect) float32 { return r.Y + r.H/2 }
	right := func(r ui.Rect) float32 { return r.X + r.W }
	roughly := func(a, b float32) bool { a -= b; return a < 2 && a > -2 }
	if !roughly(centerY(size), centerY(memory)) || !roughly(centerY(size), centerY(action)) {
		t.Fatalf("size, memory and action are not on one line: %v, %v, %v", size, memory, action)
	}
	if !roughly(right(size), right(headSize)) || !roughly(right(memory), right(headMemory)) || !roughly(right(action), right(headAction)) {
		t.Fatalf("columns do not align with the header: size %v vs %v, memory %v vs %v, action %v vs %v",
			size, headSize, memory, headMemory, action, headAction)
	}
	if !roughly(name.X, headName.X) {
		t.Fatalf("the name column is not left-aligned with the header: name %v vs header %v", name, headName)
	}
	if name.X >= size.X || size.X >= memory.X || memory.X >= action.X {
		t.Fatalf("columns are out of order: name %v, size %v, memory %v, action %v", name, size, memory, action)
	}
}

func TestPersistentStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.projects.Set([]project{testProject()})
	a.openID.Set("p-test")
	a.updateSpeaker("s1", func(sp *speaker) { sp.Name = "持久化说话人" })
	if err := a.store.SetSetting("model_id", "ming_3_0_tts_0_5b_q8_0"); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, ok := findProject(reopened.projects.Peek(), "p-test")
	if !ok || persisted.Speakers[0].Name != "持久化说话人" {
		got := ""
		if ok {
			got = persisted.Speakers[0].Name
		}
		t.Fatalf("speaker name after restart = %q", got)
	}
	if got := reopened.modelID.Peek(); got != "ming_3_0_tts_0_5b_q8_0" {
		t.Fatalf("model selection after restart = %q", got)
	}
}

type fakeEngine struct {
	wav        []byte
	err        error
	requests   chan engine.Synthesis
	converts   chan engine.Conversion
	transcript engine.Transcript
}

func (f *fakeEngine) Probe(context.Context) ([]engine.Device, string, error) {
	return []engine.Device{{Backend: "cpu", Name: "CPU", Type: "cpu"}}, "cpu", nil
}
func (*fakeEngine) SetModel(string, string, string)           {}
func (*fakeEngine) SetConversionModel(string, string, string) {}
func (*fakeEngine) SetTranscribeModel(string, string)         {}
func (*fakeEngine) Start(context.Context) error               { return nil }
func (f *fakeEngine) Synthesize(_ context.Context, req engine.Synthesis) ([]byte, error) {
	f.requests <- req
	return f.wav, f.err
}
func (f *fakeEngine) Convert(_ context.Context, req engine.Conversion) ([]byte, error) {
	if f.converts != nil {
		f.converts <- req
	}
	return f.wav, f.err
}
func (f *fakeEngine) Transcribe(context.Context, engine.Transcription) (engine.Transcript, error) {
	return f.transcript, f.err
}
func (*fakeEngine) Close() {}

func TestGenerationUsesEngineAndPersistsRealWAV(t *testing.T) {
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
	fake := &fakeEngine{wav: wav.Bytes(), requests: make(chan engine.Synthesis, 1)}
	a.engine = fake
	a.modelPath.Set(modelPath)
	a.modelAvailable.Set(true)
	a.voices.Set([]voice{{ID: "v1", Name: "本地样本", Lang: "中文", SamplePath: refPath}})
	a.projects.Set([]project{testProject()})
	projects := append([]project(nil), a.projects.Peek()...)
	projects[0].Speakers[0].VoiceID = "v1"
	a.projects.Set(projects)
	a.page.Set(pageProjects)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("台词 1：这是一句测试台词。"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 生成按角色批量进行：切到角色标签，点角色头部的生成按钮。
	if err := tt.Click("测试说话人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("生成 1 句台词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var request engine.Synthesis
	received := false
	for i := 0; i < 1000; i++ {
		select {
		case request = <-fake.requests:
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
		t.Fatal("fake engine was not called")
	}
	if request.ReferencePath != refPath || request.Language != "zh" || request.Text == "" {
		t.Fatalf("unexpected synthesis request: %#v", request)
	}
	for i := 0; i < 1000; i++ {
		tt.Frame()
		if got, _ := a.currentPeek().LineByID(1); got.Status == takeReady {
			active, ok := got.ActiveTake()
			if !ok { t.Fatal("ready line has no active take") }
			data, err := os.ReadFile(active.Path)
			if err != nil {
				t.Fatal(err)
			}
			if err := media.ValidateWAV(data); err != nil {
				t.Fatalf("stored take is invalid: %v", err)
			}
			persisted, _, err := a.store.Load()
			if err != nil {
				t.Fatal(err)
			}
			if persisted[0].Lines[0].ActiveTakeID != got.ActiveTakeID {
				t.Fatalf("take path was not persisted: %#v", persisted[0].Lines[0])
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("generation did not finish")
}

func TestGenerationFailureIsVisibleAndRetryable(t *testing.T) {
	dir := t.TempDir()
	var wav bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&wav); err != nil {
		t.Fatal(err)
	}
	modelPath, refPath := filepath.Join(dir, "model.gguf"), filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(modelPath, []byte("model fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, wav.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.Close()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.store, a.userData, a.media = st, dir, media.New()
	fake := &fakeEngine{err: errors.New("inference failed"), requests: make(chan engine.Synthesis, 1)}
	a.engine, a.modelPath = fake, ui.NewSignal(modelPath)
	a.modelAvailable.Set(true)
	a.projects.Set([]project{testProject()})
	a.page.Set(pageProjects)
	projects := append([]project(nil), a.projects.Peek()...)
	projects[0].Speakers[0].VoiceID = "v1"
	a.projects.Set(projects)
	a.voices.Set([]voice{{ID: "v1", Name: "样本声音", Lang: "中文", SamplePath: refPath}})
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("台词 1：这是一句测试台词。"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 生成按角色批量进行：切到角色标签，点角色头部的生成按钮。
	if err := tt.Click("测试说话人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("生成 1 句台词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	requested := false
	for i := 0; i < 1000; i++ {
		select {
		case <-fake.requests:
			requested = true
		default:
		}
		if requested {
			break
		}
		tt.Frame()
		runtime.Gosched()
	}
	if !requested {
		t.Fatal("fake engine was not called")
	}
	for i := 0; i < 1000; i++ {
		tt.Frame()
		got, _ := a.currentPeek().LineByID(1)
		if got.Status == takeFailed {
			if got.LatestTakeError() == "" || !tt.HasText("失败") {
				t.Fatalf("failed take error is not visible: %#v; UI=%q", got, tt.Texts())
			}
			// 重试入口位于每句台词的「更多操作」菜单中。
			if !tt.HasText("重试生成") {
				if err := tt.Click("更多操作"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if !tt.HasText("重试生成") {
				t.Fatalf("failed take has no retry action: %#v; UI=%q", got, tt.Texts())
			}
			if err := tt.Click("重试生成"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			retried := false
			for i := 0; i < 1000; i++ {
				select {
				case <-fake.requests:
					retried = true
				default:
				}
				if retried {
					break
				}
				tt.Frame()
				runtime.Gosched()
			}
			if !retried {
				t.Fatal("retry did not call the engine")
			}
			return
		}
		runtime.Gosched()
	}
	t.Fatal("generation failure did not reach the UI")
}
