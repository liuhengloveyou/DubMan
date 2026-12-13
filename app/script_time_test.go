package app

import "testing"

func TestParseScriptClock(t *testing.T) {
	tests := []struct {
		input string
		want int64
	}{
		{"00:00:00.000", 0},
		{"00:00:01.250", 1_250_000_000},
		{"01:02:03.456", 3_723_456_000_000},
		{"123:59:59.999", 446_399_999_000_000},
	}
	for _, tt := range tests {
		got, err := parseScriptClock(tt.input)
		if err != nil {
			t.Fatalf("parseScriptClock(%q): %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("parseScriptClock(%q) = %d, want %d", tt.input, got, tt.want)
		}
		if formatted := formatScriptClock(got); formatted != tt.input {
			t.Errorf("formatScriptClock(%d) = %q, want %q", got, formatted, tt.input)
		}
	}
}

func TestParseScriptClockRejectsInvalidInput(t *testing.T) {
	for _, input := range []string{
		"", "1:02:03.456", "00:60:00.000", "00:00:60.000",
		"00:00:01.2", "00:00:01.0000", "-1:00:00.000",
	} {
		if _, err := parseScriptClock(input); err == nil {
			t.Errorf("parseScriptClock(%q) expected error", input)
		}
	}
}
