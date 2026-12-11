package player

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeStream plays by draining its reader as soon as it is told to play.
type fakeStream struct {
	mu       sync.Mutex
	r        io.Reader
	playing  bool
	drained  bool
	volume   float64
	buffered int
	closed   bool
	manual   bool
}

func (s *fakeStream) Play() {
	s.mu.Lock()
	s.playing = true
	manual := s.manual
	s.mu.Unlock()
	if manual {
		return
	}
	go func() {
		io.Copy(io.Discard, s.r)
		s.mu.Lock()
		s.drained = true
		s.mu.Unlock()
	}()
}

func (s *fakeStream) Pause() {
	s.mu.Lock()
	s.playing = false
	s.mu.Unlock()
}

func (s *fakeStream) IsPlaying() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.playing && !s.drained
}

func (s *fakeStream) SetVolume(v float64) { s.volume = v }

func (s *fakeStream) BufferedSize() int { return s.buffered }

func (s *fakeStream) Close() error {
	s.closed = true
	return nil
}

type fakeSink struct {
	streams []*fakeStream
	manual  bool
}

func (f *fakeSink) NewStream(r io.Reader) stream {
	s := &fakeStream{r: r, manual: f.manual}
	f.streams = append(f.streams, s)
	return s
}

type decodeCall struct {
	path   string
	offset float64
}

func beforeEach(pcmBytes int, manual bool) (*Player, *fakeSink, *[]decodeCall) {
	var calls []decodeCall
	s := &fakeSink{manual: manual}
	p := newPlayer(s, func(path string, offset, _ float64) (io.ReadCloser, error) {
		calls = append(calls, decodeCall{path, offset})
		return io.NopCloser(bytes.NewReader(make([]byte, pcmBytes))), nil
	})
	return p, s, &calls
}

func waitForDone(t *testing.T, p *Player) {
	select {
	case <-p.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("track never finished")
	}
}

func TestPlayToTheEndSignalsDoneAndStops(t *testing.T) {
	p, s, calls := beforeEach(bytesPerSec, false)

	if err := p.Play("/song.m4a", 1, 0); err != nil {
		t.Fatal(err)
	}
	waitForDone(t, p)

	if p.State() != Stopped {
		t.Errorf("state = %v, want stopped", p.State())
	}
	if len(*calls) != 1 || (*calls)[0] != (decodeCall{"/song.m4a", 0}) {
		t.Errorf("decode calls = %v", *calls)
	}
	if !s.streams[0].closed {
		t.Error("finished stream not closed")
	}
}

func TestPausedTrackIsNotReportedFinished(t *testing.T) {
	p, s, _ := beforeEach(bytesPerSec, true)
	p.Play("/song.m4a", 1, 0)

	p.TogglePause()
	io.Copy(io.Discard, s.streams[0].r)
	time.Sleep(3 * pollInterval)

	select {
	case <-p.Done():
		t.Fatal("paused track reported finished")
	default:
	}
	if p.State() != Paused || s.streams[0].IsPlaying() {
		t.Errorf("state = %v, stream playing = %v; want paused, false", p.State(), s.streams[0].IsPlaying())
	}
	p.TogglePause()
	if p.State() != Playing {
		t.Errorf("state after second toggle = %v, want playing", p.State())
	}
}

func TestPositionCountsPulledBytesMinusBuffered(t *testing.T) {
	p, s, _ := beforeEach(10*bytesPerSec, true)
	p.Play("/song.m4a", 10, 0)
	buf := make([]byte, 3*bytesPerSec)
	io.ReadFull(s.streams[0].r, buf)
	s.streams[0].buffered = bytesPerSec

	got := p.Position()

	if got != 2 {
		t.Errorf("position = %v, want 2", got)
	}
}

func TestSeekRestartsDecodingAtTheClampedOffset(t *testing.T) {
	testCases := []struct {
		delta float64
		want  float64
	}{
		{5, 5},
		{-5, 0},
		{500, 9},
	}

	for _, tc := range testCases {
		p, _, calls := beforeEach(10*bytesPerSec, true)
		p.Play("/song.m4a", 10, 0)

		if err := p.Seek(tc.delta); err != nil {
			t.Fatal(err)
		}

		last := (*calls)[len(*calls)-1]
		if len(*calls) != 2 || last.offset != tc.want {
			t.Errorf("Seek(%v): decode calls %v, want last offset %v", tc.delta, *calls, tc.want)
		}
		if p.Position() != tc.want {
			t.Errorf("Seek(%v): position %v, want %v", tc.delta, p.Position(), tc.want)
		}
	}
}

func TestSeekWhilePausedStaysPaused(t *testing.T) {
	p, s, _ := beforeEach(10*bytesPerSec, true)
	p.Play("/song.m4a", 10, 0)
	p.TogglePause()

	p.Seek(5)

	if p.State() != Paused || s.streams[1].IsPlaying() {
		t.Errorf("state = %v, new stream playing = %v; want paused, false", p.State(), s.streams[1].IsPlaying())
	}
	if !s.streams[0].closed {
		t.Error("old stream not closed")
	}
}

func TestVolumeIsClampedAndAppliedToTheStream(t *testing.T) {
	p, s, _ := beforeEach(bytesPerSec, true)
	p.Play("/song.m4a", 1, 0)

	down := p.ChangeVolume(-0.3)
	floor := p.ChangeVolume(-5)
	ceiling := p.ChangeVolume(5)

	if down != 0.7 || floor != 0 || ceiling != 1 || s.streams[0].volume != 1 {
		t.Errorf("volumes = %v %v %v, stream %v", down, floor, ceiling, s.streams[0].volume)
	}
}

func TestStopEndsPlaybackWithoutSignallingDone(t *testing.T) {
	p, s, _ := beforeEach(bytesPerSec, true)
	p.Play("/song.m4a", 1, 0)

	p.Stop()
	time.Sleep(3 * pollInterval)

	select {
	case <-p.Done():
		t.Fatal("stopped track reported finished")
	default:
	}
	if p.State() != Stopped || !s.streams[0].closed || p.Position() != 0 {
		t.Errorf("state %v closed %v position %v", p.State(), s.streams[0].closed, p.Position())
	}
}

func TestDecodeArgsAskForRawStereoPCMFromTheOffsetAtTheGain(t *testing.T) {
	testCases := []struct {
		gain float64
		want string
	}{
		{0, "-ss 12.500 -i /a b.m4a -vn -f s16le -ac 2 -ar 44100 -"},
		{-4.25, "-ss 12.500 -i /a b.m4a -vn -af volume=-4.2dB -f s16le -ac 2 -ar 44100 -"},
	}

	for _, tc := range testCases {
		if args := strings.Join(decodeArgs("/a b.m4a", 12.5, tc.gain), " "); !strings.Contains(args, tc.want) {
			t.Errorf("gain %v: args %q lack %q", tc.gain, args, tc.want)
		}
	}
}

func TestFFmpegDecodesARealFileToTheExpectedLength(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	tone := filepath.Join(t.TempDir(), "tone.m4a")
	out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:a", "aac", tone).CombinedOutput()
	if err != nil {
		t.Fatalf("making tone: %v %s", err, out)
	}

	src, err := decodeFFmpeg(tone, 1, -3)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	pcm, _ := io.ReadAll(src)

	seconds := float64(len(pcm)) / bytesPerSec
	if seconds < 0.9 || seconds > 1.1 {
		t.Errorf("decoded %.2fs from offset 1 of a 2s tone, want about 1s", seconds)
	}
	if _, err := os.Stat(tone); err != nil {
		t.Fatal(err)
	}
}

func TestSamplesEndAtWhatIsHeardAndAreSilentBeforeTheStart(t *testing.T) {
	pcm := make([]byte, 4*bytesPerFrame)
	for i, v := range []int16{16384, -16384, 32767, 32767, -32768, 0, 8192, 8192} {
		pcm[2*i], pcm[2*i+1] = byte(v), byte(uint16(v)>>8)
	}
	s := &fakeSink{manual: true}
	p := newPlayer(s, func(string, float64, float64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(pcm)), nil
	})
	p.Play("/song.m4a", 1, 0)
	io.ReadFull(s.streams[0].r, make([]byte, len(pcm)))
	s.streams[0].buffered = bytesPerFrame

	got := p.Samples(4)

	want := []float64{0, 0, 32767.0 / 32768, -0.5}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("samples = %v, want %v", got, want)
			break
		}
	}
	p.Stop()
	if p.Samples(4) != nil {
		t.Error("stopped player still returns samples")
	}
}
