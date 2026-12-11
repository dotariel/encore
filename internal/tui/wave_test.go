package tui

import (
	"strings"
	"testing"
)

func TestWaveformDrawsEachDotColumnFromLowestToHighestSample(t *testing.T) {
	testCases := []struct {
		name    string
		samples []float64
		want    []string
	}{
		{"nothing playing", nil, []string{"⠀⠀", "⠀⠀", "⠉⠉", "⠀⠀"}},
		{"silence", []float64{0, 0, 0, 0}, []string{"⠀⠀", "⠀⠀", "⠉⠉", "⠀⠀"}},
		{"full swing", []float64{1, -1, 1, -1, 1, -1, 1, -1}, []string{"⣿⣿", "⣿⣿", "⣿⣿", "⣿⣿"}},
		{"rising", []float64{-1, -0.5, 0.5, 1}, []string{"⠀⢸", "⠀⡏", "⠀⡇", "⣸⠁"}},
	}

	for _, tc := range testCases {
		got := waveform(tc.samples, 2, 4)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: waveform = %q, want %q", tc.name, got, tc.want)
		}
	}
}
