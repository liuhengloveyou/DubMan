package voicerec

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestWriteWAVHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.wav")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, 44+960)); err != nil {
		t.Fatal(err)
	}
	if err := writeWAVHeader(file, 48000, 1, 960); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" || string(data[36:40]) != "data" {
		t.Fatalf("invalid WAV header: %q", data[:44])
	}
	if got := binary.LittleEndian.Uint32(data[4:8]); got != 996 {
		t.Fatalf("RIFF size = %d, want 996", got)
	}
	if got := binary.LittleEndian.Uint32(data[24:28]); got != 48000 {
		t.Fatalf("sample rate = %d, want 48000", got)
	}
	if got := binary.LittleEndian.Uint32(data[40:44]); got != 960 {
		t.Fatalf("data size = %d, want 960", got)
	}
}

func TestUpdatePeak(t *testing.T) {
	var level atomic.Uint64
	pcm := make([]byte, 4)
	binary.LittleEndian.PutUint16(pcm[0:2], uint16(int16(16384)))
	binary.LittleEndian.PutUint16(pcm[2:4], uint16(int16(-8192)))
	updatePeak(&level, pcm)
	if got := math.Float64frombits(level.Load()); math.Abs(got-0.5) > 0.001 {
		t.Fatalf("peak = %f, want 0.5", got)
	}
}
