package stem

import (
	"math"
	"strings"
	"testing"
)

func tone(n int, amp float64, phase int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amp * math.Sin(float64(i-phase)*0.1))
	}
	return out
}

func TestValidateAlignedPair(t *testing.T) {
	source := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	vocal := Samples{Data: tone(1000, 0.7, 0), Rate: 48000}
	inst := Samples{Data: tone(1000, 0.3, 0), Rate: 48000}
	rep, err := Validate(source, vocal, inst)
	if err != nil {
		t.Fatalf("aligned pair rejected: %v", err)
	}
	if rep.SampleCount != 1000 || rep.PhaseLagSamples != 0 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestValidateRejectsLengthMismatch(t *testing.T) {
	source := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	vocal := Samples{Data: tone(999, 0.7, 0), Rate: 48000}
	inst := Samples{Data: tone(1000, 0.3, 0), Rate: 48000}
	_, err := Validate(source, vocal, inst)
	if err == nil || !strings.Contains(err.Error(), "采样点数不一致") {
		t.Fatalf("err = %v, want length mismatch", err)
	}
}

func TestValidateRejectsPhaseOffset(t *testing.T) {
	source := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	// 人声和伴奏同时平移 5 个采样点：总和相对源有非零延迟。
	vocal := Samples{Data: tone(1000, 0.7, 5), Rate: 48000}
	inst := Samples{Data: tone(1000, 0.3, 5), Rate: 48000}
	rep, err := Validate(source, vocal, inst)
	if err == nil || rep.PhaseLagSamples == 0 {
		t.Fatalf("phase offset not detected: rep=%+v err=%v", rep, err)
	}
}

func TestValidateRejectsRateMismatch(t *testing.T) {
	source := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	vocal := Samples{Data: tone(1000, 0.7, 0), Rate: 44100}
	inst := Samples{Data: tone(1000, 0.3, 0), Rate: 48000}
	if _, err := Validate(source, vocal, inst); err == nil {
		t.Fatal("rate mismatch must fail")
	}
}

func TestValidateQualityWarnings(t *testing.T) {
	// 源有声，但伴奏轨几乎为零：必须警告伴奏丢失，而不是判失败。
	source := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	vocal := Samples{Data: tone(1000, 1, 0), Rate: 48000}
	inst := Samples{Data: make([]float32, 1000), Rate: 48000}
	rep, err := Validate(source, vocal, inst)
	if err != nil {
		t.Fatalf("quality warning must not fail validation: %v", err)
	}
	if len(rep.Warnings) == 0 {
		t.Fatal("missing quality warning for empty instrumental")
	}
}

func TestCacheKey(t *testing.T) {
	a := CacheKey("fp-1", "model-v2", "params")
	b := CacheKey("fp-1", "model-v2", "params")
	if a != b || len(a) != 64 {
		t.Fatalf("cache key unstable or malformed: %q %q", a, b)
	}
	if a == CacheKey("fp-2", "model-v2", "params") ||
		a == CacheKey("fp-1", "model-v3", "params") ||
		a == CacheKey("fp-1", "model-v2", "other") {
		t.Fatal("cache key must vary with fingerprint, model and params")
	}
}
