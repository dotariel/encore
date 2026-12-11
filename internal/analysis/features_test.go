package analysis

import (
	"encoding/binary"
	"math"
	"testing"
)

// pcm renders seconds of 8 kHz mono audio from a function of time.
func pcm(seconds float64, wave func(t float64) float64) []byte {
	n := int(seconds * outlineRate)
	out := make([]byte, 2*n)
	for i := range n {
		v := max(-1, min(1, wave(float64(i)/outlineRate)))
		binary.LittleEndian.PutUint16(out[2*i:], uint16(int16(v*32000)))
	}
	return out
}

// clicks is a short decaying burst of noise-like tone on every beat.
func clicks(bpm float64) func(float64) float64 {
	period := 60 / bpm
	return func(t float64) float64 {
		since := math.Mod(t, period)
		if since > 0.05 {
			return 0
		}
		return math.Exp(-since*80) * (math.Sin(2*math.Pi*1800*t) + 0.5*math.Sin(2*math.Pi*3100*t))
	}
}

// chords plays each chord, given as frequencies, for a second with its partials.
func chords(seq [][]float64) func(float64) float64 {
	return func(t float64) float64 {
		chord := seq[int(t)%len(seq)]
		v := 0.0
		for _, f := range chord {
			v += 0.25*math.Sin(2*math.Pi*f*t) + 0.08*math.Sin(2*math.Pi*2*f*t)
		}
		return v
	}
}

func TestTempoOfAClickTrack(t *testing.T) {
	testCases := []float64{90, 128, 75}

	for _, bpm := range testCases {
		f := features(pcm(30, clicks(bpm)), -14, 0, nil)
		if math.Abs(float64(f.BPM)-bpm) > 2 || f.BPMConfidence < 0.3 {
			t.Errorf("%v BPM clicks: got %d (confidence %.2f)", bpm, f.BPM, f.BPMConfidence)
		}
	}
}

func TestBrightnessAndEnergyRiseWithHighAndBusySound(t *testing.T) {
	low := features(pcm(10, func(t float64) float64 { return 0.5 * math.Sin(2*math.Pi*200*t) }), -14, 0, nil)
	high := features(pcm(10, func(t float64) float64 { return 0.5 * math.Sin(2*math.Pi*2400*t) }), -14, 0, nil)
	slow := features(pcm(20, clicks(72)), -20, 0, nil)
	busy := features(pcm(20, clicks(150)), -7, 0, nil)

	if low.Brightness >= high.Brightness || high.Brightness < 0.8 {
		t.Errorf("brightness low %.2f high %.2f", low.Brightness, high.Brightness)
	}
	if slow.Energy >= busy.Energy {
		t.Errorf("energy slow %.2f busy %.2f", slow.Energy, busy.Energy)
	}
}

func TestKeyOfMajorAndMinorProgressions(t *testing.T) {
	c, e, g, a, f, d, b := 261.63, 329.63, 392.0, 440.0, 349.23, 293.66, 246.94
	testCases := []struct {
		name      string
		seq       [][]float64
		key, mode string
	}{
		{"C major: C F G C", [][]float64{{c, e, g}, {f, a, 2 * c}, {g, b, 2 * d}, {c, e, g}}, "C", "major"},
		{"A minor: Am Dm E Am", [][]float64{{a / 2, c, e}, {d, f, a}, {e, 415.30, b * 2}, {a / 2, c, e}}, "A", "minor"},
	}

	for _, tc := range testCases {
		got := features(pcm(16, chords(tc.seq)), -14, 0, nil)
		if got.Key != tc.key || got.Mode != tc.mode {
			t.Errorf("%s: got %s %s (r %.2f)", tc.name, got.Key, got.Mode, got.KeyConfidence)
		}
	}
}

func TestIntroIsTheTimeUntilHalfTheLoudest(t *testing.T) {
	outline := make([]byte, 100)
	for i := 25; i < 100; i++ {
		outline[i] = 200
	}

	if got := intro(outline, 200); got != 50 {
		t.Errorf("intro = %v, want 50", got)
	}
}

func TestLoudnessRangeComesFromTheSummary(t *testing.T) {
	got := loudnessRange([]byte("Loudness range:\n    LRA:         5.0 LU\n    Threshold: -29.4 LUFS"))

	if got != 5 {
		t.Errorf("LRA = %v", got)
	}
}
