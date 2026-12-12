package media

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

func TestConvertProducesMonoWAVAndMeasuredPeaks(t *testing.T) {
	dir := t.TempDir()
	samples := make([]float32, 22050*6*2)
	for frame := 0; frame < len(samples)/2; frame++ {
		value := float32(0.25 * math.Sin(2*math.Pi*220*float64(frame)/22050))
		samples[frame*2], samples[frame*2+1] = value, value
	}
	var source bytes.Buffer
	if err := audio.NewSound(22050, 2, samples).WriteWAV(&source); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "input.wav")
	if err := os.WriteFile(input, source.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "voice", "ref.wav")
	quality, err := New().Convert(input, output)
	if err != nil {
		t.Fatal(err)
	}
	if quality.Duration.Seconds() < 5.99 || quality.Duration.Seconds() > 6.01 {
		t.Fatalf("duration = %v", quality.Duration)
	}
	if quality.Channels != 2 || quality.RMS < 0.1 || quality.Peak < 0.24 || len(quality.Peaks) < 100 {
		t.Fatalf("quality metrics do not reflect source: %#v", quality)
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
	if d.Channels() != 1 {
		t.Fatalf("output channel count = %d, want mono", d.Channels())
	}
}

func TestValidateGeneratedWAV(t *testing.T) {
	var out bytes.Buffer
	if err := audio.NewSound(16000, 1, []float32{0, 0.2, -0.2}).WriteWAV(&out); err != nil {
		t.Fatal(err)
	}
	if err := ValidateWAV(out.Bytes()); err != nil {
		t.Fatalf("valid WAV rejected: %v", err)
	}
	if err := ValidateWAV([]byte("not audio")); err == nil {
		t.Fatal("invalid audio accepted")
	}
}

func TestConvertAcceptsSamplesLongerThanTwoMinutes(t *testing.T) {
	dir := t.TempDir()
	samples := make([]float32, 16000*121)
	for i := range samples {
		samples[i] = 0.2
	}
	var source bytes.Buffer
	if err := audio.NewSound(16000, 1, samples).WriteWAV(&source); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "long.wav")
	if err := os.WriteFile(input, source.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	quality, err := New().Convert(input, filepath.Join(dir, "normalized.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if quality.Duration < 121*time.Second {
		t.Fatalf("duration = %v, want at least 121 seconds", quality.Duration)
	}
}

func TestConvertSegmentStopsAtLimitAndDurationReadsHeader(t *testing.T) {
	dir := t.TempDir()
	samples := make([]float32, 16000*90)
	for i := range samples {
		samples[i] = 0.2
	}
	var source bytes.Buffer
	if err := audio.NewSound(16000, 1, samples).WriteWAV(&source); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "long.wav")
	if err := os.WriteFile(input, source.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := New()
	duration, err := svc.Duration(input)
	if err != nil {
		t.Fatal(err)
	}
	if duration < 89*time.Second || duration > 91*time.Second {
		t.Fatalf("header duration = %v, want about 90s", duration)
	}
	output := filepath.Join(dir, "ref.wav")
	quality, err := svc.ConvertSegment(input, output, 30)
	if err != nil {
		t.Fatal(err)
	}
	if quality.Duration < 29*time.Second || quality.Duration > 31*time.Second {
		t.Fatalf("segment duration = %v, want about 30s", quality.Duration)
	}
	peaks, err := svc.PeaksSegment(input, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(peaks) < 2500 || len(peaks) > 3100 {
		t.Fatalf("peaks in 30s = %d, want about 3000", len(peaks))
	}
}
