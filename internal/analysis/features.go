package analysis

import (
	"encoding/binary"
	"math"
	"math/cmplx"

	"encore/internal/library"
)

// Version is the analysis these features come from; songs measured by an older one are
// measured again in the background.
const Version = 2

const (
	onsetWindow, onsetHop   = 512, 64 // 64 ms windows every 8 ms at 8 kHz
	chromaWindow, chromaHop = 4096, 2048
	minBPM, maxBPM          = 60.0, 190.0
	// Tempos outside this band are halved or doubled into it when that is nearly as likely.
	foldLow, foldHigh = 70.0, 160.0
	// keyFloor is the correlation below which a key is left unsaid.
	keyFloor = 0.5
)

var (
	keyNames = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	// The Krumhansl-Schmuckler key profiles, from C.
	majorProfile = [12]float64{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}
	minorProfile = [12]float64{6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}
)

// features measures 8 kHz mono PCM. integrated and lra come from ebur128, outline from the
// same PCM. Energy is the mean of three parts an agent can reason about: brightness, tempo
// (60 to 160 BPM) and how loud the master is (-20 to -6 LUFS). Onset counts were tried and
// came out near 4 a second for every song, ballads included.
func features(pcm []byte, integrated, lra float64, outline []byte) *library.Features {
	x := samples(pcm)
	f := &library.Features{V: Version, LRA: math.Round(lra*10) / 10}
	if len(x) < onsetWindow*4 {
		return f
	}
	flux, centroid := spectral(x)
	bpm, conf := tempo(flux)
	if bpm > 0 {
		f.BPM, f.BPMConfidence = int(math.Round(bpm)), round2(conf)
	}
	f.Brightness = round2(clamp((centroid - 600) / 1000))
	loud := 0.5
	if !math.IsInf(integrated, 0) && integrated > silentLUFS {
		loud = clamp((integrated + 20) / 14)
	}
	pace := 0.5
	if f.BPM > 0 {
		pace = clamp((float64(f.BPM) - 60) / 100)
	}
	f.Energy = round2((f.Brightness + pace + loud) / 3)
	if key, mode, r := detectKey(x); r >= keyFloor {
		f.Key, f.Mode, f.KeyConfidence = key, mode, round2(r)
	}
	f.Intro = intro(outline, float64(len(x))/outlineRate)
	return f
}

func samples(pcm []byte) []float64 {
	x := make([]float64, len(pcm)/2)
	for i := range x {
		x[i] = float64(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	return x
}

// spectral returns the onset strength per hop (positive log-magnitude flux) and the
// song's spectral centroid in Hz, weighted by magnitude so the bass does not swamp it.
func spectral(x []float64) (flux []float64, centroid float64) {
	win := hann(onsetWindow)
	prev := make([]float64, onsetWindow/2)
	buf := make([]complex128, onsetWindow)
	var weighted, total float64
	for start := 0; start+onsetWindow <= len(x); start += onsetHop {
		for i := range buf {
			buf[i] = complex(x[start+i]*win[i], 0)
		}
		fft(buf)
		var f float64
		for k := 1; k < onsetWindow/2; k++ {
			mag := cmplx.Abs(buf[k])
			lm := math.Log1p(100 * mag)
			if d := lm - prev[k]; d > 0 {
				f += d
			}
			prev[k] = lm
			weighted += mag * float64(k) * outlineRate / onsetWindow
			total += mag
		}
		flux = append(flux, f)
	}
	if total > 0 {
		centroid = weighted / total
	}
	return flux, centroid
}

// tempo autocorrelates the onset strength over the lags of minBPM to maxBPM.
func tempo(flux []float64) (bpm, confidence float64) {
	fps := float64(outlineRate) / onsetHop
	o := centered(flux)
	lo, hi := int(60*fps/maxBPM), int(math.Ceil(60*fps/minBPM))
	if hi*2 >= len(o) {
		return 0, 0
	}
	ac := make([]float64, 2*hi+2)
	for lag := 0; lag < len(ac); lag++ {
		var s float64
		for i := 0; i+lag < len(o); i++ {
			s += o[i] * o[i+lag]
		}
		ac[lag] = s / float64(len(o)-lag)
	}
	if ac[0] <= 0 {
		return 0, 0
	}
	best := lo
	for lag := lo; lag <= hi; lag++ {
		if ac[lag] > ac[best] {
			best = lag
		}
	}
	if ac[best] <= 0 {
		return 0, 0
	}
	lag := refine(ac, best)
	bpm = 60 * fps / lag
	switch {
	case bpm < foldLow && ac[best/2] >= 0.5*ac[best]:
		bpm *= 2
	case bpm > foldHigh && 2*best < len(ac) && ac[2*best] >= 0.5*ac[best]:
		bpm /= 2
	}
	// The beat's share of the signal's own power: near 1 for a metronome, 0.3 to 0.8 for
	// music with a clear beat, lower for rubato and ambient.
	return bpm, clamp((ac[best]/ac[0] - 0.2) / 0.5)
}

// refine places a peak between lags by a parabola through it and its neighbours.
func refine(ac []float64, i int) float64 {
	if i <= 0 || i >= len(ac)-1 {
		return float64(i)
	}
	a, b, c := ac[i-1], ac[i], ac[i+1]
	d := a - 2*b + c
	if d == 0 {
		return float64(i)
	}
	return float64(i) + 0.5*(a-c)/d
}

// detectKey folds the spectrum from 65 Hz to 2 kHz into 12 pitch classes and correlates the
// result with the major and minor profiles in every key.
func detectKey(x []float64) (key, mode string, r float64) {
	win := hann(chromaWindow)
	var chroma [12]float64
	buf := make([]complex128, chromaWindow)
	for start := 0; start+chromaWindow <= len(x); start += chromaHop {
		for i := range buf {
			buf[i] = complex(x[start+i]*win[i], 0)
		}
		fft(buf)
		for k := 1; k < chromaWindow/2; k++ {
			hz := float64(k) * outlineRate / chromaWindow
			if hz < 65 || hz > 2000 {
				continue
			}
			pc := (int(math.Round(12*math.Log2(hz/440)+69))%12 + 12) % 12
			chroma[pc] += cmplx.Abs(buf[k])
		}
	}
	r = -1
	for tonic := range 12 {
		for _, p := range []struct {
			name    string
			profile [12]float64
		}{{"major", majorProfile}, {"minor", minorProfile}} {
			var rotated [12]float64
			for i := range 12 {
				rotated[(i+tonic)%12] = p.profile[i]
			}
			if c := pearson(chroma[:], rotated[:]); c > r {
				key, mode, r = keyNames[tonic], p.name, c
			}
		}
	}
	return key, mode, r
}

// intro is the seconds until the outline first reaches half its loudest.
func intro(outline []byte, seconds float64) float64 {
	for i, v := range outline {
		if v >= 128 {
			return math.Round(float64(i)/float64(len(outline))*seconds*10) / 10
		}
	}
	return 0
}

func hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
	}
	return w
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

func centered(v []float64) []float64 {
	mean, _ := stats(v)
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x - mean
	}
	return out
}

func stats(v []float64) (mean, sd float64) {
	for _, x := range v {
		mean += x
	}
	mean /= float64(len(v))
	for _, x := range v {
		sd += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(sd / float64(len(v)))
}

func pearson(a, b []float64) float64 {
	ma, _ := stats(a)
	mb, _ := stats(b)
	var num, da, db float64
	for i := range a {
		num += (a[i] - ma) * (b[i] - mb)
		da += (a[i] - ma) * (a[i] - ma)
		db += (b[i] - mb) * (b[i] - mb)
	}
	if da == 0 || db == 0 {
		return 0
	}
	return num / math.Sqrt(da*db)
}

func clamp(v float64) float64 { return min(max(v, 0), 1) }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
