package media

import "testing"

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
