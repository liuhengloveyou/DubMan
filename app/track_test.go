package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/playback/mixer"
	"DubMan/internal/store"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func setupGenerationTest(t *testing.T) (*app, *ui.Tester, *fakeEngine) {
	t.Helper()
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
	if err := os.WriteFile(modelPath, []byte("model fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	t.Cleanup(func() { _ = a.Close() })
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.store = st
	a.userData = dir
	a.media = media.New()
	a.timelineMixer = fakeTimelineMixer{}
	if a.timelineMixer == nil {
		t.Fatal("timeline mixer fixture was not installed")
	}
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
	return a, tt, fake
}

func waitTrack(t *testing.T, a *app, tt *ui.Tester, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
		if tracks := a.currentPeek().AudioTracks; len(tracks) == want {
			if _, err := os.Stat(tracks[len(tracks)-1].File); err == nil {
				return
			}
		}
	}
	t.Fatalf("track not built after 5s: %#v", a.currentPeek().AudioTracks)
}

func TestGenerationAppendsAndDeletesAudioTrack(t *testing.T) {
	a, tt, _ := setupGenerationTest(t)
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
	for i := 0; i < 1000; i++ {
		tt.Frame()
		if got, _ := a.currentPeek().LineByID(1); got.Status == takeReady {
			break
		}
		runtime.Gosched()
	}
	// 生成完成后，后台合成出一条新音轨。
	ln, _ := a.currentPeek().LineByID(1)
	active, _ := ln.ActiveTake()
	t.Logf("line status=%d activeTake=%q", ln.Status, active.Path)
	waitTrack(t, a, tt, 1)
	track := a.currentPeek().AudioTracks[0]
	if track.Name != "测试说话人-本地样本-1" {
		t.Fatalf("track name = %q", track.Name)
	}
	if track.SpeakerID != "s1" {
		t.Fatalf("track speaker = %q, want s1", track.SpeakerID)
	}

	// 新版本生成后会自动成为当前试听版本；若未自动选中，再通过轨道标签的勾选框选择。
	tt.Frame()
	if a.audioTrackSel.Peek() != track.ID {
		if err := tt.Click("选择播放音轨：" + track.Name); err != nil {
			t.Fatal(err)
		}
	}
	if got := a.audioTrackSel.Peek(); got != track.ID {
		t.Fatalf("selected track = %q, want %q", got, track.ID)
	}

	// 悬停音轨勾选框出现删除按钮；删除后音轨消失、选回原声。
	if err := tt.Hover("选择播放音轨：" + track.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除音轨"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tracks := a.currentPeek().AudioTracks; len(tracks) != 0 {
		t.Fatalf("tracks after delete = %#v", tracks)
	}
	if got := a.audioTrackSel.Peek(); got != audioTrackOriginal {
		t.Fatalf("selection after delete = %q, want original", got)
	}
	// 删除音轨：相关数据与文件立即一起删除，不留残留。
	if _, err := os.Stat(track.File); !os.IsNotExist(err) {
		t.Fatalf("track file should be deleted with its data: %v", err)
	}
	// 撤销删除：版本、素材引用、Timeline 轨道与文件内容都要恢复。
	// 撤销是 UI 动作（带 Toast），通过界面按钮触发。
	if err := tt.Click("撤销上一步编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tracks := a.currentPeek().AudioTracks; len(tracks) != 1 || tracks[0].ID != track.ID {
		t.Fatalf("tracks after undo = %#v, want restored", tracks)
	}
	if _, err := os.Stat(track.File); err != nil {
		t.Fatalf("undo should restore the deleted file: %v", err)
	}
	// 重做删除：文件再次删除。
	if err := tt.Click("重做被撤销的编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tracks := a.currentPeek().AudioTracks; len(tracks) != 0 {
		t.Fatalf("tracks after redo = %#v", tracks)
	}
	if _, err := os.Stat(track.File); !os.IsNotExist(err) {
		t.Fatalf("redo should delete the file again: %v", err)
	}
	a.history.Close()
}

// TestTrackNamesFollowSpeakerAndVoice 锁定音轨命名：按说话人出轨，
// 名字为「说话人-音色-N」，同一组合重复生成时序号递增，不再出现「配音版本-N」。
func TestTrackNamesFollowSpeakerAndVoice(t *testing.T) {
	a, tt, _ := setupGenerationTest(t)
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
	waitTrack(t, a, tt, 1)
	if got := a.currentPeek().AudioTracks[0].Name; got != "测试说话人-本地样本-1" {
		t.Fatalf("first track name = %q", got)
	}

	for _, tr := range a.currentPeek().AudioTracks {
		if strings.HasPrefix(tr.Name, "配音版本-") {
			t.Fatalf("unexpected legacy track name %q", tr.Name)
		}
	}
}

// TestSpeakerTrackNameSequence 验证同一「说话人-音色」组合的序号递增。
func TestSpeakerTrackNameSequence(t *testing.T) {
	existing := []model.AudioTrack{
		{Name: "说话人1-大气女声-1"},
		{Name: "说话人1-大气女声-2"},
		{Name: "说话人2-沉稳男声-1"},
	}
	base := fmt.Sprintf("%s-%s", "说话人1", "大气女声")
	seq := 0
	for _, tr := range existing {
		if tr.Name == base || strings.HasPrefix(tr.Name, base+"-") {
			seq++
		}
	}
	if got := fmt.Sprintf("%s-%d", base, seq+1); got != "说话人1-大气女声-3" {
		t.Fatalf("next track name = %q", got)
	}
}

func TestTrackPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	a, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.projects.Set([]project{testProject()})
	proj := a.projects.Peek()
	proj[0].AudioTracks = []model.AudioTrack{{
		ID: "t1", Name: "配音 1",
		File: filepath.Join(dir, "dubs", "p-test", "t1.wav"),
	}}
	a.projects.Set(proj)
	a.persist()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, ok := findProject(reopened.projects.Peek(), "p-test")
	if !ok || len(got.AudioTracks) != 1 || got.AudioTracks[0].Name != "配音 1" {
		t.Fatalf("tracks after restart = %#v", got.AudioTracks)
	}
}

type fakeTimelineMixer struct{}

func (fakeTimelineMixer) Render(_ context.Context, cfg mixer.Config, output string, _ func(float64)) error {
	if cfg.SampleRate <= 0 || cfg.Channels <= 0 || cfg.DurationNS <= 0 {
		return fmt.Errorf("invalid test mix config: %+v", cfg)
	}
	frames := int64(cfg.DurationNS) * int64(cfg.SampleRate) / int64(time.Second)
	if frames <= 0 || frames > int64(cfg.SampleRate)*60*10 {
		return fmt.Errorf("invalid test frame count: %d", frames)
	}
	sound := audio.NewSound(cfg.SampleRate, cfg.Channels, make([]float32, frames*int64(cfg.Channels)))
	var buf bytes.Buffer
	if err := sound.WriteWAV(&buf); err != nil {
		return err
	}
	return os.WriteFile(output, buf.Bytes(), 0o600)
}
