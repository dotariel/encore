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
