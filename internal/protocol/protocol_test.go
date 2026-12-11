package protocol

import (
	"math"
	"path/filepath"
	"testing"
)

func TestSamplesSurviveTheRoundTripToInt16Precision(t *testing.T) {
	in := []float64{0, 1, -1, 0.5, -0.25, 3, -3}

	out := DecodeSamples(EncodeSamples(in))

	want := []float64{0, 1, -1, 0.5, -0.25, 1, -1}
	for i := range want {
		if len(out) != len(want) || math.Abs(out[i]-want[i]) > 1.0/32767 {
			t.Fatalf("round trip = %v, want %v", out, want)
		}
	}
}

func TestDecodeSamplesRejectsBrokenInput(t *testing.T) {
	testCases := []string{"not base64!", "AAE"}

	for _, tc := range testCases {
		if got := DecodeSamples(tc); got != nil {
			t.Errorf("DecodeSamples(%q) = %v, want nil", tc, got)
		}
	}
}

func TestSocketPathPrefersTheOverrideThenTheRuntimeDir(t *testing.T) {
	t.Setenv("TAPEDECK_SOCKET", "/x/y.sock")
	override := SocketPath()
	t.Setenv("TAPEDECK_SOCKET", "")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/501")
	runtime := SocketPath()

	if override != "/x/y.sock" || runtime != filepath.Join("/run/user/501", "tapedeck.sock") {
		t.Errorf("override %q runtime %q", override, runtime)
	}
}

func TestParseTimeReadsSecondsOrMinutesAndSeconds(t *testing.T) {
	testCases := []struct {
		text string
		want float64
		bad  bool
	}{
		{"90", 90, false},
		{"1:30", 90, false},
		{"0:02.5", 2.5, false},
		{"1:xx", 0, true},
		{"-5", 0, true},
	}

	for _, tc := range testCases {
		got, err := ParseTime(tc.text)
		if got != tc.want || (err != nil) != tc.bad {
			t.Errorf("ParseTime(%q) = %v, %v", tc.text, got, err)
		}
	}
}
