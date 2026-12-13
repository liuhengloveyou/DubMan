package media

import (
	"testing"

	"DubMan/internal/model"
)

func TestParseRatio(t *testing.T) {
	for _, tc := range []struct {
		input string
		num, den int64
	}{
		{"30000/1001", 30000, 1001},
		{"25/1", 25, 1},
		{"0/0", 0, 0},
		{"N/A", 0, 0},
	} {
		n, d := parseRatio(tc.input)
		if n != tc.num || d != tc.den {
			t.Fatalf("parseRatio(%q) = %d/%d, want %d/%d", tc.input, n, d, tc.num, tc.den)
		}
	}
}

func TestParseDecimalSecondsNSIsExact(t *testing.T) {
	for _, tc := range []struct {
		input string
		want int64
	}{
		{"0.000001", 1_000},
		{"1.001", 1_001_000_000},
		{"-0.125", -125_000_000},
		{"N/A", 0},
	} {
		if got := parseDecimalSecondsNS(tc.input); got != tc.want {
			t.Fatalf("parseDecimalSecondsNS(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}
}


func TestDeriveMediaDurationUsesStreamEndRelativeToContainerOrigin(t *testing.T) {
	streams := []model.StreamInfo{
		{CodecType: "video", StartTimeNS: 200_000_000, DurationNS: 12_000_000_000},
		{CodecType: "audio", StartTimeNS: 0, DurationNS: 12_200_000_000},
	}
	got := deriveMediaDurationNS(200_000_000, true, 12_000_000_000, streams)
	if got != 12_000_000_000 {
		t.Fatalf("duration = %d ns, want 12s", got)
	}
}

func TestDeriveMediaDurationUsesEarliestStreamWhenContainerStartIsMissing(t *testing.T) {
	streams := []model.StreamInfo{
		{CodecType: "video", StartTimeNS: 200_000_000, DurationNS: 12_000_000_000},
		{CodecType: "audio", StartTimeNS: 0, DurationNS: 12_400_000_000},
		{CodecType: "subtitle", StartTimeNS: -500_000_000, DurationNS: 30_000_000_000},
	}
	got := deriveMediaDurationNS(0, false, 12_000_000_000, streams)
	if got != 12_400_000_000 {
		t.Fatalf("duration = %d ns, want 12.4s; non A/V streams must not affect media span", got)
	}
}

func TestDeriveMediaDurationFallsBackToContainerWhenStreamDurationsAreUnknown(t *testing.T) {
	got := deriveMediaDurationNS(200_000_000, true, 12_500_000_000, []model.StreamInfo{
		{CodecType: "video", StartTimeNS: 200_000_000},
		{CodecType: "audio", StartTimeNS: 200_000_000},
	})
	if got != 12_500_000_000 {
		t.Fatalf("duration = %d ns, want 12.5s", got)
	}
}
