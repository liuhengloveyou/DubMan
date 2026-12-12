package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/playback"

	"github.com/egoist/mygo/audio"
)

// writeTestWAV 生成一段时长约 1 秒的可播放 WAV。
func writeTestWAV(t *testing.T, dir, name string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := audio.NewSound(16000, 1, make([]float32, 16000)).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// 场景：试听统一走 Controller。playAudio 后状态为 Playing，镜像信号就位。
func TestPlayAudioUsesController(t *testing.T) {
	a, tt := mount(t)
	path := writeTestWAV(t, t.TempDir(), "a.wav")
	a.playAudio(path, "测试试听")
	tt.Frame()

	if s := a.playback.Snapshot(); !s.Playing() {
		t.Fatalf("controller not playing: %+v", s)
	}
	if a.audioPlayingLabel.Peek() != "测试试听" {
		t.Fatalf("label = %q", a.audioPlayingLabel.Peek())
	}
	if a.audioPlayer.Peek() == nil {
		t.Fatal("audioPlayer mirror not set")
	}
	a.closeAudioPlayer()
	tt.Frame()
	if s := a.playback.Snapshot(); s.State != 0 { // StateIdle == 0
		t.Fatalf("after stop state = %+v", s)
	}
	if a.audioPlayer.Peek() != nil || a.audioPlayingLabel.Peek() != "" {
		t.Fatalf("preview UI not cleared: player=%v label=%q", a.audioPlayer.Peek(), a.audioPlayingLabel.Peek())
	}
}

// 场景：连续两次试听，旧会话被停止；结束后统一清除所有试听标志。
func TestSuccessivePreviewsClearAllFlags(t *testing.T) {
	a, tt := mount(t)
	dir := t.TempDir()
	p1 := writeTestWAV(t, dir, "a.wav")
	p2 := writeTestWAV(t, dir, "b.wav")

	a.dubPlaying.Set(true)
	a.ttsSampleID.Set("voice-1")
	a.clonePreview.Set(true)

	a.playAudio(p1, "换声音轨")
	// 马上再播第二个：Controller 必须先停掉第一个会话。
	a.playAudio(p2, "语音")
	tt.Frame()
	if s := a.playback.Snapshot(); !s.Playing() {
		t.Fatalf("second preview not playing: %+v", s)
	}

	// Stop 后统一回调清掉所有试听标志。
	a.closeAudioPlayer()
	tt.Frame()
	if a.dubPlaying.Peek() || a.ttsSampleID.Peek() != "" || a.clonePreview.Peek() {
		t.Fatalf("stale preview flags remain after stop: dub=%v tts=%q clone=%v",
			a.dubPlaying.Peek(), a.ttsSampleID.Peek(), a.clonePreview.Peek())
	}
}

// 场景：clearPreviewUI 由统一回调在“结束”时调用，过期的旧会话通知不生效。
func TestStaleSnapshotDoesNotClearNewSession(t *testing.T) {
	a, tt := mount(t)
	path := writeTestWAV(t, t.TempDir(), "a.wav")

	a.playAudio(path, "语音")
	tt.Frame()
	gen := a.playback.Snapshot().Generation

	// 模拟旧会话（generation 更小）的结束通知迟到。
	a.syncPlaybackUI(makeIdleSnapshot(gen - 1))
	tt.Frame()
	if a.audioPlayingLabel.Peek() != "语音" {
		t.Fatalf("stale snapshot cleared new session: label=%q", a.audioPlayingLabel.Peek())
	}

	// 当前会话的结束通知应当清空。
	a.syncPlaybackUI(makeIdleSnapshot(gen))
	tt.Frame()
	if a.audioPlayingLabel.Peek() != "" {
		t.Fatalf("current end snapshot did not clear: label=%q", a.audioPlayingLabel.Peek())
	}
}

// 场景：stopDubPlayer 只停止视频跟随会话，不影响正在进行的独立试听。
func TestStopDubPlayerKeepsPreviewSession(t *testing.T) {
	a, tt := mount(t)
	p := writeTestWAV(t, t.TempDir(), "dub.wav")

	// 启动一个独立试听会话。
	a.playAudio(p, "语音")
	tt.Frame()
	if s := a.playback.Snapshot(); s.Mode != playback.ModeAudioPreview || !s.Playing() {
		t.Fatalf("preview session not started: %+v", s)
	}

	// 此时并没有 timeline 会话，stopDubPlayer 不应影响试听。
	a.stopDubPlayer()
	tt.Frame()
	if s := a.playback.Snapshot(); s.Mode != playback.ModeAudioPreview || !s.Playing() {
		t.Fatalf("stopDubPlayer killed the preview session: %+v", s)
	}
}

// makeIdleSnapshot 构造一个指定 generation 的 Idle 快照用于测试。
func makeIdleSnapshot(gen uint64) playback.Snapshot {
	return playback.Snapshot{State: playback.StateIdle, Generation: gen}
}
