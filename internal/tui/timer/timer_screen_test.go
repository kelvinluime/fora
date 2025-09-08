package timer

import (
	"testing"
	"time"
)

func TestDurationToMMSS(t *testing.T) {
	tests := []struct {
		d        time.Duration
		expected string
	}{
		{0, "00:00"},
		{time.Minute, "01:00"},
		{2*time.Minute + 3*time.Second, "02:03"},
		{59 * time.Second, "00:59"},
	}

	for _, tt := range tests {
		if got := durationToMMSS(tt.d); got != tt.expected {
			t.Errorf("durationToMMSS(%v) = %s, want %s", tt.d, got, tt.expected)
		}
	}
}
