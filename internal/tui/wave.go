package tui

import "strings"

const (
	maxVizRows = 16
	// waveSamples is about 50ms of audio, a few cycles of a low note.
	waveSamples = 2205
)

type visualizer int

const (
	vizWave visualizer = iota
	vizSpectrum
	vizOff
)

var vizNames = [...]string{"waveform", "spectrum", "off"}

// brailleDots holds the bit for each dot of a braille cell, by row then column.
var brailleDots = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// waveform draws samples in [-1, 1] as braille, two dot columns and four dot rows per
// cell. Each dot column spans its samples' lowest to highest value, starting from the
// sample before it so steep slopes stay joined, and silence is a flat line.
func waveform(samples []float64, width, rows int) []string {
	cols, dots := width*2, rows*4
	cells := make([][]rune, rows)
	for r := range cells {
		cells[r] = make([]rune, width)
	}
	for x := range cols {
		lo, hi := 0.0, 0.0
		from, to := x*len(samples)/cols, (x+1)*len(samples)/cols
		if from > 0 {
			from--
		}
		for i, s := range samples[from:to] {
			if i == 0 || s < lo {
				lo = s
			}
			if i == 0 || s > hi {
				hi = s
			}
		}
		for y := dotRow(hi, dots); y <= dotRow(lo, dots); y++ {
			cells[y/4][x/2] |= brailleDots[y%4][x%2]
		}
	}
	lines := make([]string, rows)
	for r, row := range cells {
		var b strings.Builder
		for _, c := range row {
			b.WriteRune(0x2800 + c)
		}
		lines[r] = b.String()
	}
	return lines
}

// dotRow maps a sample to a dot row, 1 at the top and -1 at the bottom.
func dotRow(s float64, dots int) int {
	s = min(max(s, -1), 1)
	return min(int((1-s)/2*float64(dots)), dots-1)
}
