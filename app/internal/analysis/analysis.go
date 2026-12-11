// Package analysis measures a song once: its loudness, to level it, and its outline, the
// shape the stage draws as the progress bar.
package analysis

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"encore/internal/library"
)

const (
	// TargetLUFS is the loudness songs are leveled to, what streaming services use.
	TargetLUFS = -14.0
	// peakCeiling keeps a raised song's peak below clipping, in dBFS.
	peakCeiling = -1.0
	// silentLUFS is what ebur128 reports when there is nothing loud enough to measure.
	silentLUFS = -70.0
	maxGain    = 12.0
	// OutlineBuckets is how many spans an outline cuts a song into.
	OutlineBuckets = 512
	outlineRate    = 8000
)

type Result struct {
	Gain     float64
	Outline  []byte
	Features *library.Features
}

// run is swapped in tests; it runs ffmpeg and returns its stdout and stderr.
var run = func(ctx context.Context, args []string) ([]byte, []byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// Analyze decodes the song once, measuring its loudness on one branch and writing low-rate
// mono PCM for the outline on the other. It uses ebur128 rather than loudnorm, which
// measures the same integrated loudness but upsamples to 192 kHz and runs twenty times slower.
func Analyze(ctx context.Context, path string) (Result, error) {
	stdout, stderr, err := run(ctx, args(path))
	if err != nil {
		return Result{}, fmt.Errorf("analyzing %s: %w: %s", path, err, lastLine(stderr))
	}
	in, peak, err := loudness(stderr)
	if err != nil {
		return Result{}, err
	}
	outline := Outline(stdout, OutlineBuckets)
	return Result{Gain: Gain(in, peak), Outline: outline, Features: features(stdout, in, loudnessRange(stderr), outline)}, nil
}

func args(path string) []string {
	return []string{
		"-nostdin", "-hide_banner", "-i", path,
		"-filter_complex", fmt.Sprintf(
			"asplit=2[l][o];[l]ebur128=peak=sample:framelog=quiet[lo];[o]aresample=%d,pan=mono|c0=0.5*c0+0.5*c1[oo]",
			outlineRate),
		"-map", "[lo]", "-f", "null", "-",
		"-map", "[oo]", "-f", "s16le", "pipe:1",
	}
}

var (
	rangeLine      = regexp.MustCompile(`LRA:\s+(-?[\d.]+) LU`)
	integratedLine = regexp.MustCompile(`I:\s+(-?[\d.]+|-inf) LUFS`)
	peakLine       = regexp.MustCompile(`Peak:\s+(-?[\d.]+|-inf) dBFS`)
)

// loudness reads the integrated loudness and sample peak from ebur128's summary, the last
// it prints on stderr.
func loudness(stderr []byte) (integrated, peak float64, err error) {
	is, ps := integratedLine.FindAllSubmatch(stderr, -1), peakLine.FindAllSubmatch(stderr, -1)
	if len(is) == 0 || len(ps) == 0 {
		return 0, 0, fmt.Errorf("ffmpeg printed no loudness measurement")
	}
	return parseDB(is[len(is)-1][1]), parseDB(ps[len(ps)-1][1]), nil
}

// loudnessRange is ebur128's LRA in LU, 0 when it printed none.
func loudnessRange(stderr []byte) float64 {
	m := rangeLine.FindAllSubmatch(stderr, -1)
	if len(m) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(string(m[len(m)-1][1]), 64)
	return v
}

func parseDB(text []byte) float64 {
	v, err := strconv.ParseFloat(string(text), 64)
	if err != nil {
		return math.Inf(-1)
	}
	return v
}

// Gain is the dB that brings a song to TargetLUFS without pushing its peak past the
// ceiling, within ±maxGain. A song too quiet or short to measure gets none.
func Gain(integrated, peak float64) float64 {
	if integrated <= silentLUFS || math.IsNaN(integrated) {
		return 0
	}
	g := TargetLUFS - integrated
	if !math.IsInf(peak, 0) && !math.IsNaN(peak) {
		g = min(g, peakCeiling-peak)
	}
	g = min(max(g, -maxGain), maxGain)
	return math.Round(g*10) / 10
}

// Outline cuts little-endian int16 PCM into buckets spans and gives each its RMS, scaled
// so the loudest is 255.
func Outline(pcm []byte, buckets int) []byte {
	n := len(pcm) / 2
	rms := make([]float64, buckets)
	loudest := 0.0
	for b := range buckets {
		from, to := b*n/buckets, (b+1)*n/buckets
		if to <= from {
			continue
		}
		sum := 0.0
		for i := from; i < to; i++ {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
			sum += v * v
		}
		rms[b] = math.Sqrt(sum / float64(to-from))
		loudest = max(loudest, rms[b])
	}
	out := make([]byte, buckets)
	if loudest == 0 {
		return out
	}
	for b, v := range rms {
		out[b] = byte(math.Round(v / loudest * 255))
	}
	return out
}

func lastLine(text []byte) string {
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	return lines[len(lines)-1]
}
