package analysis

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGainLevelsWithinThePeakCeilingAndLimits(t *testing.T) {
	testCases := []struct {
		integrated, peak, want float64
	}{
		{-20, -8, 6},
		{-20, -3, 2},
		{-8, -0.5, -6},
		{-40, -30, 12},
		{-2, 0, -12},
		{-70, math.Inf(-1), 0},
		{math.Inf(-1), math.Inf(-1), 0},
	}

	for _, tc := range testCases {
		if got := Gain(tc.integrated, tc.peak); got != tc.want {
			t.Errorf("Gain(%v, %v) = %v, want %v", tc.integrated, tc.peak, got, tc.want)
		}
	}
}

func TestOutlineScalesEachSpansRMSToTheLoudest(t *testing.T) {
	pcm := make([]byte, 8)
	for i, v := range []int16{1000, -1000, 500, -500} {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(v))
	}

	got := Outline(pcm, 2)
	silent := Outline(make([]byte, 8), 4)

	if got[0] != 255 || got[1] != 128 || string(silent) != "\x00\x00\x00\x00" {
		t.Errorf("outline %v silent %v", got, silent)
	}
}

func TestAnalyzeReadsTheLoudnessSummary(t *testing.T) {
	original := run
	defer func() { run = original }()
	run = func(context.Context, []string) ([]byte, []byte, error) {
		stderr := `[Parsed_ebur128_1 @ 0x1] Summary:

  Integrated loudness:
    I:         -20.0 LUFS
    Threshold: -30.4 LUFS

  Sample peak:
    Peak:       -8.0 dBFS`
		return make([]byte, 4096), []byte(stderr), nil
	}

	got, err := Analyze(context.Background(), "x.m4a")

	if err != nil || got.Gain != 6 || len(got.Outline) != OutlineBuckets {
		t.Errorf("result %v, %d buckets, err %v", got.Gain, len(got.Outline), err)
	}
}

func TestAnalyzeReportsFfmpegsLastWords(t *testing.T) {
	original := run
	defer func() { run = original }()
	run = func(context.Context, []string) ([]byte, []byte, error) {
		return nil, []byte("line one\nx.m4a: Invalid data found"), errors.New("exit status 1")
	}

	_, err := Analyze(context.Background(), "x.m4a")

	if err == nil || err.Error() != "analyzing x.m4a: exit status 1: x.m4a: Invalid data found" {
		t.Errorf("err = %v", err)
	}
}

func TestAnalyzeARealToneWithFfmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	tone := filepath.Join(t.TempDir(), "tone.m4a")
	out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-af", "volume=-20dB", "-ac", "2", "-c:a", "aac", tone).CombinedOutput()
	if err != nil {
		t.Fatalf("making tone: %v %s", err, out)
	}

	got, err := Analyze(context.Background(), tone)

	if err != nil || got.Gain <= 0 || len(got.Outline) != OutlineBuckets || got.Outline[OutlineBuckets/2] < 200 {
		t.Errorf("gain %v outline middle %d err %v", got.Gain, got.Outline[OutlineBuckets/2], err)
	}
}
