package media

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/audio"
)

func TestAnalyzeAudioFileFindsSilenceAndActivity(t *testing.T) {
	const rate = 16000
	samples := make([]float32, rate*2)
	for i := rate / 2; i < rate*3/2; i++ {
		samples[i] = float32(0.25 * math.Sin(2*math.Pi*220*float64(i)/rate))
	}
	var wav bytes.Buffer
	if err := audio.NewSound(rate, 1, samples).WriteWAV(&wav); err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "analysis.wav")
	if err := os.WriteFile(path, wav.Bytes(), 0o600); err != nil { t.Fatal(err) }
	got, err := AnalyzeAudioFile(path)
	if err != nil { t.Fatal(err) }
	if got.SampleRate != rate || got.SampleFrames != rate*2 || got.DurationNS != 2_000_000_000 {
		t.Fatalf("unexpected stream metadata: %+v", got)
	}
	if got.ActivityRatio < 0.4 || got.ActivityRatio > 0.6 {
		t.Fatalf("activity ratio = %v, want about 0.5", got.ActivityRatio)
	}
	if len(got.SilenceIntervals) == 0 || len(got.ActivityIntervals) == 0 {
		t.Fatalf("missing silence/activity intervals: %+v", got)
	}
	if len(got.Warnings) == 0 { t.Fatal("analysis must disclose heuristic activity semantics") }
}

func TestAnalyzeAudioFileRejectsEmptyAndInvalidFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.wav")
	if err := os.WriteFile(path, []byte("bad"), 0o600); err != nil { t.Fatal(err) }
	if _, err := AnalyzeAudioFile(path); err == nil { t.Fatal("invalid audio accepted") }
}

func TestExtractAudioStreamUsesExplicitStreamAndProducesASRFormat(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("uses a small shell fake for FFmpeg argument inspection") }
	dir := t.TempDir()
	input := filepath.Join(dir, "source.wav")
	var wav bytes.Buffer
	samples := make([]float32, 16000)
	for i := range samples { samples[i] = 0.1 }
	if err := audio.NewSound(16000, 1, samples).WriteWAV(&wav); err != nil { t.Fatal(err) }
	if err := os.WriteFile(input, wav.Bytes(), 0o600); err != nil { t.Fatal(err) }
	argsPath := filepath.Join(dir, "args.txt")
	fake := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsPath + "\"\nfor last do :; done\ncp \"" + input + "\" \"$last\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil { t.Fatal(err) }
	output := filepath.Join(dir, "out.wav")
	got, err := ExtractAudioStream(context.Background(), fake, input, 3, output, 16000)
	if err != nil { t.Fatal(err) }
	if got.StreamIndex != 3 || got.SampleRate != 16000 || got.Channels != 1 || got.SampleCount != 16000 {
		t.Fatalf("extraction = %+v", got)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil { t.Fatal(err) }
	if !bytes.Contains(args, []byte("0:3")) || !bytes.Contains(args, []byte("aresample=16000")) {
		t.Fatalf("FFmpeg did not receive exact stream/resampler args: %s", args)
	}
}
