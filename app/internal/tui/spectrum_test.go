package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBandLevelsPeakInTheBandHoldingATone(t *testing.T) {
	tone := make([]float64, spectrumSamples)
	for i := range tone {
		tone[i] = math.Sin(2 * math.Pi * 1000 * float64(i) / sampleRate)
	}

	levels := bandLevels(tone, 10)

	// Ten bands from 40Hz to 16kHz put 1kHz in the sixth.
	if levels[5] < 0.9 || levels[0] > 0.1 || levels[9] > 0.1 {
		t.Errorf("levels = %.2f, want the sixth near 1 and the ends near 0", levels)
	}
}

func TestBandLevelsOfTooFewSamplesAreSilent(t *testing.T) {
	levels := bandLevels(nil, 4)

	if len(levels) != 4 || levels[0] != 0 || levels[3] != 0 {
		t.Errorf("levels = %v, want four zeros", levels)
	}
}

func TestSpectrumBarsDrawLevelsCapsAndReflection(t *testing.T) {
	got := spectrumBars([]float64{0, 0.5, 1}, []float64{0.5, 0.5, 1}, 2, newStyles(themeNamed("encore")))

	want := []string{
		"▁ ▁ █",
		"▁ █ █",
		"  ▀ ▀",
		"    ▀",
		"     ",
	}
	if strings.Join(stripAll(got), "|") != strings.Join(want, "|") {
		t.Errorf("bars =\n%s\nwant\n%s", strings.Join(stripAll(got), "\n"), strings.Join(want, "\n"))
	}
}

func TestPeaksHoldThenFall(t *testing.T) {
	peaks := fallPeaks(nil, []float64{0.8, 0.2})

	peaks = fallPeaks(peaks, []float64{0.1, 0.5})

	if math.Abs(peaks[0]-(0.8-peakFall)) > 1e-9 || peaks[1] != 0.5 {
		t.Errorf("peaks = %v, want %v and 0.5", peaks, 0.8-peakFall)
	}
}

func stripAll(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}
