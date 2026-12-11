package tui

import (
	"fmt"
	"math"
	"math/cmplx"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	// spectrumSamples is a power of two for the FFT, about 46ms of audio.
	spectrumSamples = 2048
	sampleRate      = 44100
	lowestHz        = 40
	highestHz       = 16000
	floorDB         = -60
)

const (
	reflectionRows = 3
	// peakFall is how far a peak cap drops each tick, a full height in about two seconds.
	peakFall = 0.025
)

var (
	barLevels = []rune(" ▁▂▃▄▅▆▇█")
	// barFrom and barTo are the gradient's ends, light gray on the left to mauve.
	barFrom         = [3]float64{0xd6, 0xd6, 0xd6}
	barTo           = [3]float64{0x9c, 0x88, 0xa8}
	reflectionGrays = []string{"238", "236", "234"}
)

// spectrumBars draws each level in [0, 1] as a bar one cell wide with a gap after it,
// low notes on the left. A cap marks each peak once it is a row above its bar, and the
// bars' feet are mirrored, dimmer, below the baseline.
func spectrumBars(levels, peaks []float64, rows int) []string {
	lines := make([]string, rows+reflectionRows)
	for r := range lines {
		var b strings.Builder
		for i, level := range levels {
			if i > 0 {
				b.WriteByte(' ')
			}
			eighths := int(math.Round(level * float64(rows*8)))
			if r >= rows {
				k := r - rows
				cell := " "
				switch {
				case eighths >= (k+1)*8 || (k == 0 && eighths >= 4):
					cell = "▀"
				case k == 0 && eighths > 0:
					cell = "▔"
				}
				b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(reflectionGrays[k])).Render(cell))
				continue
			}
			fill := min(max(eighths-(rows-1-r)*8, 0), 8)
			if r == rows-1 {
				fill = max(fill, 1)
			}
			cell := string(barLevels[fill])
			if fill == 0 && i < len(peaks) && capRow(peaks[i], rows) == r {
				cell = "▁"
			}
			b.WriteString(barStyleAt(i, len(levels)).Render(cell))
		}
		lines[r] = b.String()
	}
	return lines
}

// capRow is the row just above a peak, where its cap sits.
func capRow(peak float64, rows int) int {
	eighths := int(math.Round(peak * float64(rows*8)))
	return rows - 1 - eighths/8
}

func barStyleAt(i, n int) lipgloss.Style {
	t := 0.0
	if n > 1 {
		t = float64(i) / float64(n-1)
	}
	var c [3]int
	for j := range c {
		c[j] = int(barFrom[j] + (barTo[j]-barFrom[j])*t)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])))
}

// fallPeaks holds each peak until its level passes it, letting it drop by peakFall a tick.
func fallPeaks(peaks, levels []float64) []float64 {
	next := make([]float64, len(levels))
	for i, level := range levels {
		next[i] = level
		if i < len(peaks) {
			next[i] = max(level, peaks[i]-peakFall)
		}
	}
	return next
}

// bandLevels returns each band's loudest bin in [0, 1], from floorDB to full scale.
func bandLevels(samples []float64, bands int) []float64 {
	levels := make([]float64, bands)
	if len(samples) < spectrumSamples {
		return levels
	}
	n := spectrumSamples
	bins := make([]complex128, n)
	for i, s := range samples[len(samples)-n:] {
		hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
		bins[i] = complex(s*hann, 0)
	}
	fft(bins)
	binHz := float64(sampleRate) / float64(n)
	ratio := math.Pow(highestHz/lowestHz, 1/float64(bands))
	for b := range levels {
		lo := lowestHz * math.Pow(ratio, float64(b))
		from := int(lo / binHz)
		to := max(int(lo*ratio/binHz), from+1)
		peak := 0.0
		for k := from; k < to && k < n/2; k++ {
			peak = max(peak, cmplx.Abs(bins[k]))
		}
		// A full-scale sine through a Hann window peaks at n/4.
		db := 20 * math.Log10(peak/(float64(n)/4)+1e-12)
		levels[b] = min(max((db-floorDB)/-floorDB, 0), 1)
	}
	return levels
}

// fft transforms x in place; len(x) must be a power of two.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := range size / 2 {
				a, b := x[start+k], x[start+k+size/2]*w
				x[start+k], x[start+k+size/2] = a+b, a-b
				w *= step
			}
		}
	}
}
