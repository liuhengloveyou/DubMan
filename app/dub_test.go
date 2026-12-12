package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/store"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// fakeMuxer 记录封装请求并产出输出文件。
type fakeMuxer struct {
	calls   []string
	failN   int // 前 failN 次调用返回错误
	failErr error
}

func (m *fakeMuxer) Mux(_ context.Context, video, audioPath, out string, _ float64, _ func(float64)) error {
	m.calls = append(m.calls, video+"|"+audioPath+"|"+out)
	if m.failN > 0 {
		m.failN--
		return m.failErr
	}
	return os.WriteFile(out, []byte("fake mp4"), 0o600)
}

func dubFixtureWAV(t *testing.T, dir string, seconds float64) string {
	t.Helper()
	n := int(8000 * seconds)
	samples := make([]float32, n)
	for i := range samples {
		samples[i] = 0.4
	}
	var buf bytes.Buffer
	if err := audio.NewSound(8000, 1, samples).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "video-audio.wav")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func dubTestApp(t *testing.T) (*app, *ui.Tester, string, *fakeEngine, *fakeMuxer) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp()
	a.store, a.userData = st, dir
	a.media = media.New()
	a.downloader = download.New(dir)
	eng := &fakeEngine{wav: mustWAVBytes(t, 0.3), converts: make(chan engine.Conversion, 16)}
	a.engine = eng
	mux := &fakeMuxer{}
	a.muxer = mux
	tt := ui.NewTester(a.view, 1240, 800)
	return a, tt, dir, eng, mux
}

func mustWAVBytes(t *testing.T, seconds float64) []byte {
	t.Helper()
	n := int(8000 * seconds)
	samples := make([]float32, n)
	for i := range samples {
		samples[i] = 0.3
	}
	var buf bytes.Buffer
	if err := audio.NewSound(8000, 1, samples).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDubPageEmptyGuide(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1240, 800)
	a.page.Set(4)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("view has untracked signal reads: %v", untracked)
	}
	for _, want := range []string{"视频改音色", "选择视频", "换声会替换整条音轨"} {
		if !tt.HasText(want) {
			t.Errorf("dub empty page lacks %q: %q", want, tt.Texts())
		}
	}
}

func TestDubNavShowsInRail(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	if !tt.HasText("改音色") {
		t.Errorf("rail lacks 改音色: %q", tt.Texts())
	}
}

func TestSetupDubReadsDurationAndPersists(t *testing.T) {
	a, _, dir, _, _ := dubTestApp(t)
	defer a.Close()
	src := dubFixtureWAV(t, dir, 1.5)
	a.setupDub(src)
	dub := a.dub.Peek()
	if dub == nil || dub.VideoPath != src || dub.Duration != 1.5 {
		t.Fatalf("dub = %+v", dub)
	}
	// 持久化：重新读库能看到。
	dubs, err := a.store.LoadDubs()
	if err != nil {
		t.Fatal(err)
	}
	if len(dubs) != 1 || dubs[0].VideoPath != src {
		t.Fatalf("dubs not persisted: %+v", dubs)
	}
	// 换视频：旧任务的工作目录被清掉。
	a.setupDub(dubFixtureWAV(t, dir, 2.0))
	if _, err := os.Stat(a.dubDir()); err == nil {
		entries, _ := os.ReadDir(a.dubDir())
		if len(entries) > 1 {
			t.Errorf("old dub workdir should be removed, got %d entries", len(entries))
		}
	}
}

func TestDubFlowConvertsSegmentsAndAssembles(t *testing.T) {
	a, tt, dir, eng, mux := dubTestApp(t)
	defer a.Close()
	src := dubFixtureWAV(t, dir, 1.2) // 1.2 秒 → 30 秒切段规则下只有 1 段
	// 用小段长验证多段：临时把段长调小不可行（常量），改用 2.5 秒 → 仍 1 段。
	// 直接验证：切段、逐段转换、拼回、持久化。
	src = dubFixtureWAV(t, dir, 1.2)
	voiceRef := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(voiceRef, mustWAVBytes(t, 0.3), 0o600); err != nil {
		t.Fatal(err)
	}
	a.voices.Set([]voice{{ID: "v1", Name: "克隆声音", Lang: "中文", SamplePath: voiceRef}})
	a.dubVoiceID.Set("v1")
	a.setupDub(src)
	a.modelAvailableIDs.Set([]string{"seed_vc_mlx_q8_0"})
	a.dubModelID.Set("seed_vc_mlx_q8_0")

	a.page.Set(4)
	tt.Frame()
	// 引擎未接入源分离：必须先显式确认会替换整条音轨（含背景音乐）。
	if err := tt.Click("我已知悉：未接入人声分离，换声会替换整条音轨（含背景音乐）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("开始换声"); err != nil {
		t.Fatal(err)
	}
	waitDubDone(t, tt, a)

	// 引擎收到的是切段文件，参考样本是声音库样本。
	var got []engine.Conversion
	for i := 0; i < 16; i++ {
		select {
		case req := <-eng.converts:
			got = append(got, req)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if len(got) != 1 {
		t.Fatalf("convert calls = %d, want 1", len(got))
	}
	if !containsPath(got[0].AudioPath, a.dubDir()) {
		t.Errorf("audio path outside dub dir: %q", got[0].AudioPath)
	}
	if got[0].ReferencePath != voiceRef {
		t.Errorf("reference = %q, want %q", got[0].ReferencePath, voiceRef)
	}
	dub := a.dub.Peek()
	if dub == nil || dub.TrackPath == "" {
		t.Fatalf("track not assembled: %+v", dub)
	}
	// 页面要真实反映状态：结果区、导出按钮、段状态。
	tt.Frame()
	for _, want := range []string{"换声结果", "导出成片", "共 1 段 · 完成 1 · 失败 0"} {
		if !tt.HasText(want) {
			t.Errorf("dub page lacks %q: %q", want, tt.Texts())
		}
	}
	if !tt.HasText("停止播放") && !tt.HasText("试听整轨") {
		t.Errorf("dub page lacks playback button: %q", tt.Texts())
	}
	if _, err := os.Stat(dub.TrackPath); err != nil {
		t.Fatalf("track file missing: %v", err)
	}
	// 结果持久化
	dubs, err := a.store.LoadDubs()
	if err != nil {
		t.Fatal(err)
	}
	if len(dubs) != 1 || dubs[0].TrackPath != dub.TrackPath {
		t.Fatalf("track not persisted: %+v", dubs)
	}
	// 全部段都完成
	if !dub.AllReady() {
		t.Fatalf("segments not ready: %+v", dub.Segments)
	}
	// 换声音会作废旧结果
	a.dubVoiceID.Set("v1") // 未变化，不应清除
	a.dubVoiceID.Set("v2")
	tt.Frame()
	dub = a.dub.Peek()
	if dub.TrackPath != "" {
		t.Errorf("switching voice should invalidate the track")
	}
	if mux.calls != nil {
		t.Errorf("no export expected yet")
	}
}

// runDubExport 以 channel 把 post 收敛回测试主 goroutine，
// 保证信号写入都在同一线程（与真实 ui.Post 的序列化一致），
// 并等封装完全结束后再返回。
func runDubExport(t *testing.T, tt *ui.Tester, a *app, out string) {
	t.Helper()
	posts := make(chan func(), 64)
	go a.exportDubTo(out, func(fn func()) { posts <- fn })
	deadline := time.Now().Add(3 * time.Second)
	calm := 0
	for time.Now().Before(deadline) {
		select {
		case fn := <-posts:
			fn()
			tt.Frame()
		case <-time.After(2 * time.Millisecond):
		}
		tt.Frame()
		runtime.Gosched()
		if !a.dubExporting.Peek() {
			// 再确认一轮：最终 post 可能还没到。
			calm++
			if calm > 2 && len(posts) == 0 {
				return
			}
		} else {
			calm = 0
		}
	}
	t.Fatal("export did not finish")
}

func TestDubExportUsesMuxerAndPersists(t *testing.T) {
	a, tt, dir, _, mux := dubTestApp(t)
	defer a.Close()
	out := filepath.Join(dir, "out.mp4")
	src := dubFixtureWAV(t, dir, 1.0)
	a.voices.Set([]voice{{ID: "v1", Name: "克隆声音", SamplePath: src}})
	a.dubVoiceID.Set("v1")
	a.setupDub(src)
	// 直接构造完成态
	segments := []model.DubSegment{{ID: 1, Start: 0, End: 1.0, Status: takeReady, TakePath: filepath.Join(dir, "conv.wav")}}
	if err := os.WriteFile(segments[0].TakePath, mustWAVBytes(t, 1.0), 0o600); err != nil {
		t.Fatal(err)
	}
	track := filepath.Join(dir, "track.wav")
	if err := os.WriteFile(track, mustWAVBytes(t, 1.0), 0o600); err != nil {
		t.Fatal(err)
	}
	dub := a.dub.Peek()
	dub.Segments = segments
	dub.TrackPath = track
	a.dub.Set(dub)

	runDubExport(t, tt, a, out)
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("export output missing: %v", err)
	}
	if len(mux.calls) != 1 {
		t.Fatalf("mux calls = %d, want 1", len(mux.calls))
	}
	stored := a.dub.Peek()
	if !stored.Exported || stored.ExportPath != out {
		t.Fatalf("export not persisted: %+v", stored)
	}
}

func TestDubExportFailureIsVisible(t *testing.T) {
	a, tt, dir, _, mux := dubTestApp(t)
	defer a.Close()
	out := filepath.Join(dir, "out.mp4")
	src := dubFixtureWAV(t, dir, 1.0)
	a.voices.Set([]voice{{ID: "v1", Name: "克隆声音", SamplePath: src}})
	a.dubVoiceID.Set("v1")
	a.setupDub(src)
	dub := a.dub.Peek()
	dub.Segments = []model.DubSegment{{ID: 1, Start: 0, End: 1.0, Status: takeReady, TakePath: src}}
	dub.TrackPath = src
	a.dub.Set(dub)

	mux.failN = 1
	mux.failErr = errors.New("disk full")
	runDubExport(t, tt, a, out)
	if a.dubExportError.Peek() == "" {
		t.Fatalf("export error not shown: %+v", a.dubExportError.Peek())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("failed export should not leave output")
	}
}

// 方案 §8.1：未接入源分离时，未勾选知悉确认不得开始换声。
func TestDubRequiresStemAcknowledgement(t *testing.T) {
	a, tt, dir, eng, _ := dubTestApp(t)
	defer a.Close()
	src := dubFixtureWAV(t, dir, 1.2)
	voiceRef := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(voiceRef, mustWAVBytes(t, 0.3), 0o600); err != nil {
		t.Fatal(err)
	}
	a.voices.Set([]voice{{ID: "v1", Name: "克隆声音", Lang: "中文", SamplePath: voiceRef}})
	a.dubVoiceID.Set("v1")
	a.setupDub(src)
	a.modelAvailableIDs.Set([]string{"seed_vc_mlx_q8_0"})
	a.dubModelID.Set("seed_vc_mlx_q8_0")
	a.page.Set(4)
	tt.Frame()
	if err := tt.Click("开始换声"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case <-eng.converts:
		t.Fatal("VC started without separation acknowledgement")
	case <-time.After(100 * time.Millisecond):
	}
	if !strings.Contains(a.dubBlockReason(), "人声/伴奏分离") {
		t.Fatalf("unexpected block reason: %q", a.dubBlockReason())
	}
}

// waitDubDone 轮询直到换声任务结束（成功或失败）。
func waitDubDone(t *testing.T, tt *ui.Tester, a *app) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !a.dubWorking.Peek() {
			runtime.Gosched()
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("dub flow did not finish; working=%v err=%q", a.dubWorking.Peek(), a.dubError.Peek())
}

func containsPath(path, prefix string) bool {
	if len(path) < len(prefix) {
		return false
	}
	return path[:len(prefix)] == prefix
}
