//go:build !cgo

package voicerec

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"DubMan/internal/platform"
)

// fakeFFmpeg 用一个脚本冒充内置 ffmpeg：输出固定 PCM，收到 q 后退出。
// 这样无需真实麦克风也能验证 WAV 写入、错误处理与进程收尾。
func fakeFFmpeg(t *testing.T, script string, pcm []byte) *recorder {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本夹具仅用于 Unix")
	}
	dir := t.TempDir()
	pcmPath := filepath.Join(dir, "pcm.bin")
	if err := os.WriteFile(pcmPath, pcm, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, platform.FFmpegName())
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DubMan_FFMPEG_DIR", dir)
	t.Setenv("DubMan_AUDIO_DEVICE", ":0")
	t.Setenv("DUBMAN_FAKE_PCM", pcmPath)
	r, err := NewRecorder()
	if err != nil {
		t.Fatal(err)
	}
	return r.(*recorder)
}

func testPCM() []byte {
	pcm := make([]byte, 4800) // 50ms @48kHz 单声道 s16le
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:i+2], 0x4000)
	}
	return pcm
}

const normalScript = `cat "$DUBMAN_FAKE_PCM"
while IFS= read -r line; do
  [ "$line" = "q" ] && exit 0
done
exit 0
`

func TestFFmpegRecorderWritesWAV(t *testing.T) {
	pcm := testPCM()
	r := fakeFFmpeg(t, normalScript, pcm)
	path := filepath.Join(t.TempDir(), "record.wav")
	if err := r.Start(path); err != nil {
		t.Fatal(err)
	}
	if !r.Recording() {
		t.Fatal("recorder should be active after Start")
	}
	if r.Level() <= 0 {
		t.Fatal("peak level should reflect captured PCM")
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	if r.Recording() || r.Level() != 0 {
		t.Fatal("recorder should be idle after Stop")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 44+len(pcm) || string(data[44:]) != string(pcm) {
		t.Fatalf("WAV payload mismatch: len=%d", len(data))
	}
	if string(data[0:4]) != "RIFF" || string(data[36:40]) != "data" ||
		binary.LittleEndian.Uint32(data[40:44]) != uint32(len(pcm)) ||
		binary.LittleEndian.Uint32(data[24:28]) != 48000 {
		t.Fatalf("invalid WAV header: %v", data[:44])
	}
	if err := r.Stop(); err == nil {
		t.Fatal("Stop without an active session should fail")
	}
}

func TestFFmpegRecorderReportsStartupFailure(t *testing.T) {
	r := fakeFFmpeg(t, "echo 'microphone permission denied' >&2\nexit 1\n", nil)
	path := filepath.Join(t.TempDir(), "record.wav")
	err := r.Start(path)
	if err == nil || !strings.Contains(err.Error(), "microphone permission denied") {
		t.Fatalf("Start error = %v, want stderr detail", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed recording should not leave a file: %v", err)
	}
	if r.Recording() {
		t.Fatal("failed Start must not leave an active session")
	}
}

func TestFFmpegRecorderStopKillsHungProcess(t *testing.T) {
	r := fakeFFmpeg(t, `cat "$DUBMAN_FAKE_PCM"
while IFS= read -r line; do :; done
`, testPCM())
	path := filepath.Join(t.TempDir(), "record.wav")
	if err := r.Start(path); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Stop() }()
	select {
	case <-done: // 卡住的进程被强制结束后仍能收尾
	case <-time.After(10 * time.Second):
		t.Fatal("Stop hung on a non-responsive capture process")
	}
	if r.Recording() {
		t.Fatal("session should be cleared after Stop")
	}
}
