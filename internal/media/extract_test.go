package media

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/audio"
)

func TestExtractAudioResamplesTo16kMono(t *testing.T) {
	dir := t.TempDir()
	const rate = 48000
	samples := make([]float32, rate*2*2) // 2 秒立体声
	for frame := 0; frame < len(samples)/2; frame++ {
		value := float32(0.3 * math.Sin(2*math.Pi*220*float64(frame)/rate))
		samples[frame*2], samples[frame*2+1] = value, value
	}
	var source bytes.Buffer
	if err := audio.NewSound(rate, 2, samples).WriteWAV(&source); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "input.wav")
	if err := os.WriteFile(input, source.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "asr", "audio.wav")
	seconds, err := New().ExtractAudio(input, output, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if seconds < 1.99 || seconds > 2.01 {
		t.Fatalf("duration = %v, want 2s", seconds)
	}
	f, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		t.Fatal(err)
	}
	if d.Channels() != 1 || d.SampleRate() != 16000 {
		t.Fatalf("output = %d channels at %d Hz, want mono 16 kHz", d.Channels(), d.SampleRate())
	}
}
