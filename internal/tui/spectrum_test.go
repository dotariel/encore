package tui

import (
	"math"
	"testing"
)

func TestSpectrumRaisesTheBarHoldingATone(t *testing.T) {
	tone := make([]float64, spectrumSamples)
	for i := range tone {
		tone[i] = math.Sin(2 * math.Pi * 1000 * float64(i) / sampleRate)
	}

	got := spectrum(tone, 20, 4)

	// Ten bars from 40Hz to 16kHz put 1kHz in the sixth, at column 10.
	top, bottom := []rune(got[0]), []rune(got[3])
	if top[10] == ' ' {
		t.Errorf("1kHz bar does not reach the top:\n%s", join(got))
	}
	if top[0] != ' ' || bottom[0] != '▁' || top[18] != ' ' || bottom[18] != '▁' {
		t.Errorf("bars far from 1kHz are raised:\n%s", join(got))
	}
	if bottom[1] != ' ' {
		t.Errorf("no gap between bars:\n%s", join(got))
	}
}

func TestSpectrumOfSilenceIsABaseline(t *testing.T) {
	testCases := []struct {
		name    string
		samples []float64
	}{
		{"nothing playing", nil},
		{"silence", make([]float64, spectrumSamples)},
	}

	for _, tc := range testCases {
		got := spectrum(tc.samples, 5, 2)
		if got[0] != "     " || got[1] != "▁ ▁ ▁" {
			t.Errorf("%s: spectrum = %q", tc.name, got)
		}
	}
}

func join(lines []string) string {
	s := ""
	for _, l := range lines {
		s += l + "\n"
	}
	return s
}
