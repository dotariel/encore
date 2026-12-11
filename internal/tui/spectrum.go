package tui

import (
	"math"
	"math/cmplx"
)

const (
	// spectrumSamples is a power of two for the FFT, about 46ms of audio.
	spectrumSamples = 2048
	sampleRate      = 44100
	lowestHz        = 40
	highestHz       = 16000
	floorDB         = -60
)

var barLevels = []rune(" ▁▂▃▄▅▆▇█")

// spectrum draws the loudness of log-spaced frequency bands, low notes on the left,
// as bars one cell wide with a gap between them. The bottom row always shows a sliver,
// so silence is a baseline.
func spectrum(samples []float64, width, rows int) []string {
	levels := bandLevels(samples, (width+1)/2)
	lines := make([]string, rows)
	for r := range rows {
		line := make([]rune, width)
		for x := range line {
			line[x] = ' '
		}
		for i, level := range levels {
			fill := int(math.Round(level*float64(rows*8))) - (rows-1-r)*8
			if r == rows-1 {
				fill = max(fill, 1)
			}
			line[2*i] = barLevels[min(max(fill, 0), 8)]
		}
		lines[r] = string(line)
	}
	return lines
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
