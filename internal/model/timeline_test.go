package model

import (
	"math"
	"testing"
)

func TestClipDurationAndEnd(t *testing.T) {
	c := Clip{StartNS: 5_000_000_000, SourceInNS: 2_000_000_000, SourceOutNS: 6_000_000_000}
	if got := c.DurationNS(); got != 4_000_000_000 {
		t.Fatalf("DurationNS = %d, want 4e9", got)
	}
	if got := c.EndNS(); got != 9_000_000_000 {
		t.Fatalf("EndNS = %d, want 9e9", got)
	}
}

func TestSampleConversionRoundTrip(t *testing.T) {
	for _, ns := range []int64{0, 1_000_000_000, 1_234_567_890, 60_000_000_000} {
		for _, rate := range []int{8000, 24000, 44100, 48000} {
			samples := NSToSamples(ns, rate)
			back := SamplesToNS(samples, rate)
			// 量化误差不超过一个采样点。
			one := SamplesToNS(1, rate)
			if back < ns-one || back > ns+one {
				t.Errorf("ns=%d rate=%d samples=%d back=%d", ns, rate, samples, back)
			}
		}
	}
}

func TestSampleConversionInvalidRate(t *testing.T) {
	if got := NSToSamples(1_000_000_000, 0); got != 0 {
		t.Fatalf("NSToSamples with rate=0 = %d, want 0", got)
	}
	if got := SamplesToNS(1000, 0); got != 0 {
		t.Fatalf("SamplesToNS with rate=0 = %d, want 0", got)
	}
}

func TestTimelineNormalize(t *testing.T) {
	tl := Timeline{Tracks: []Track{{
		ID: "a", Type: TrackAudio, Volume: 0,
		Clips: []Clip{{AssetID: "x", SourceInNS: 5, SourceOutNS: 3, Volume: -1, FadeInNS: -2}},
	}}}
	tl.Normalize()
	tr := tl.Tracks[0]
	if tr.Volume != 1 {
		t.Fatalf("track volume = %v, want 1", tr.Volume)
	}
	c := tr.Clips[0]
	if c.SourceOutNS != 5 || c.Volume != 1 || c.FadeInNS != 0 {
		t.Fatalf("clip not normalized: %+v", c)
	}
}

func TestSecondsConversion(t *testing.T) {
	if got := SecondsToNS(1.25); got != 1_250_000_000 {
		t.Fatalf("SecondsToNS = %d", got)
	}
	if got := NStoSeconds(1_500_000_000); got != 1.5 {
		t.Fatalf("NStoSeconds = %v", got)
	}
}

func TestClipDurationUsesPlaybackRate(t *testing.T) {
	c := Clip{StartNS: 1_000_000_000, SourceInNS: 2_000_000_000, SourceOutNS: 6_000_000_000, PlaybackRate: 2}
	if got := c.DurationNS(); got != 2_000_000_000 {
		t.Fatalf("2x clip duration = %d, want 2s", got)
	}
	if got := c.EndNS(); got != 3_000_000_000 {
		t.Fatalf("2x clip end = %d, want 3s", got)
	}
	c.PlaybackRate = 0
	if got := c.DurationNS(); got != 4_000_000_000 {
		t.Fatalf("legacy zero-rate clip duration = %d, want 4s", got)
	}
}

func TestTimeConversionsSaturateInsteadOfOverflowing(t *testing.T) {
	if got := NSToSamples(1<<62, int(^uint(0)>>1)); got != int64(^uint64(0)>>1) {
		t.Fatalf("NSToSamples overflow = %d, want MaxInt64", got)
	}
	if got := SamplesToNS(1<<62, 8_000); got != int64(^uint64(0)>>1) {
		t.Fatalf("SamplesToNS overflow = %d, want MaxInt64", got)
	}
	if got := SecondsToNS(-1.25); got != -1_250_000_000 {
		t.Fatalf("negative legacy timestamp = %d, want -1250000000", got)
	}
}

func TestClipDurationRejectsInvalidAndOverflowingRanges(t *testing.T) {
	for _, c := range []Clip{
		{SourceInNS: -1, SourceOutNS: 1_000_000_000},
		{SourceInNS: 2, SourceOutNS: 1},
		{SourceInNS: 0, SourceOutNS: 1_000_000_000, PlaybackRate: math.NaN()},
		{SourceInNS: 0, SourceOutNS: int64(^uint64(0) >> 1), PlaybackRate: 0.5},
	} {
		if got := c.DurationNS(); got != 0 {
			t.Errorf("invalid clip %+v duration = %d, want 0", c, got)
		}
	}
	c := Clip{StartNS: int64(^uint64(0) >> 1), SourceOutNS: 1}
	if got := c.EndNS(); got != 0 {
		t.Fatalf("overflowing clip end = %d, want 0", got)
	}
}
