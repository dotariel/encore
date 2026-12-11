package player

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	sampleRate    = 44100
	channels      = 2
	bytesPerFrame = channels * 2
	bytesPerSec   = sampleRate * bytesPerFrame
	pollInterval  = 100 * time.Millisecond
	// ringBytes holds the PCM pulled ahead of the speaker plus a window to draw.
	ringBytes = 2 * bytesPerSec
)

type State int

const (
	Stopped State = iota
	Playing
	Paused
)

func (s State) String() string {
	return [...]string{"stopped", "playing", "paused"}[s]
}

type stream interface {
	Play()
	Pause()
	IsPlaying() bool
	SetVolume(float64)
	BufferedSize() int
	Close() error
}

type sink interface {
	NewStream(r io.Reader) stream
}

type otoSink struct {
	ctx *oto.Context
}

func (s otoSink) NewStream(r io.Reader) stream { return s.ctx.NewPlayer(r) }

// decodeFFmpeg streams the file from offset seconds as raw stereo PCM, which is all oto
// plays, raised or lowered by gain dB.
func decodeFFmpeg(path string, offset, gain float64) (io.ReadCloser, error) {
	cmd := exec.Command("ffmpeg", decodeArgs(path, offset, gain)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting ffmpeg: %w", err)
	}
	return &process{ReadCloser: out, cmd: cmd}, nil
}

func decodeArgs(path string, offset, gain float64) []string {
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.FormatFloat(offset, 'f', 3, 64),
		"-i", path, "-vn",
	}
	if gain != 0 {
		args = append(args, "-af", "volume="+strconv.FormatFloat(gain, 'f', 1, 64)+"dB")
	}
	return append(args, "-f", "s16le", "-ac", strconv.Itoa(channels), "-ar", strconv.Itoa(sampleRate), "-")
}

type process struct {
	io.ReadCloser
	cmd *exec.Cmd
}

func (p *process) Close() error {
	_ = p.cmd.Process.Kill()
	p.ReadCloser.Close()
	return p.cmd.Wait()
}

// counter counts the bytes the stream has pulled, to work out the position, and keeps
// the latest of them for the visualizer.
type counter struct {
	mu   sync.Mutex
	r    io.Reader
	n    int64
	eof  bool
	ring []byte
}

func newCounter(r io.Reader) *counter {
	return &counter{r: r, ring: make([]byte, ringBytes)}
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.mu.Lock()
	for _, b := range p[:n] {
		c.ring[c.n%ringBytes] = b
		c.n++
	}
	if err != nil {
		c.eof = true
	}
	c.mu.Unlock()
	return n, err
}

func (c *counter) read() (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n, c.eof
}

// frames returns count mono samples in [-1, 1] ending at byte end, silent where the
// ring has none.
func (c *counter) frames(end int64, count int) []float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	end -= end % bytesPerFrame
	out := make([]float64, count)
	for i := range out {
		at := end - int64(count-i)*bytesPerFrame
		if at < 0 || at < c.n-ringBytes {
			continue
		}
		var sum int
		for ch := range channels {
			b := at + int64(ch*2)
			sum += int(int16(uint16(c.ring[b%ringBytes]) | uint16(c.ring[(b+1)%ringBytes])<<8))
		}
		out[i] = float64(sum) / channels / 32768
	}
	return out
}

type Player struct {
	mu       sync.Mutex
	sink     sink
	decode   func(path string, offset, gain float64) (io.ReadCloser, error)
	path     string
	duration float64
	gain     float64
	start    float64
	src      io.ReadCloser
	count    *counter
	stream   stream
	state    State
	volume   float64
	gen      int
	done     chan struct{}
}

// New opens the default audio output. oto allows one context per process.
func New() (*Player, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate:   sampleRate,
		ChannelCount: channels,
		Format:       oto.FormatSignedInt16LE,
	})
	if err != nil {
		return nil, fmt.Errorf("opening audio output: %w", err)
	}
	<-ready
	return newPlayer(otoSink{ctx}, decodeFFmpeg), nil
}

func newPlayer(s sink, decode func(path string, offset, gain float64) (io.ReadCloser, error)) *Player {
	return &Player{sink: s, decode: decode, volume: 1, done: make(chan struct{}, 1)}
}

// Done receives once each time a track plays to its end.
func (p *Player) Done() <-chan struct{} { return p.done }

// Play starts path from the beginning, leveled by gain dB (0 for none); seeks keep the gain.
func (p *Player) Play(path string, duration, gain float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.duration, p.gain = path, duration, gain
	return p.startAt(0)
}

func (p *Player) startAt(offset float64) error {
	p.closeLocked()
	src, err := p.decode(p.path, offset, p.gain)
	if err != nil {
		p.state = Stopped
		return err
	}
	p.src = src
	p.count = newCounter(src)
	p.start = offset
	p.stream = p.sink.NewStream(p.count)
	p.stream.SetVolume(p.volume)
	p.stream.Play()
	p.state = Playing
	p.gen++
	go p.watch(p.gen)
	return nil
}

// watch polls for the end of the track; oto signals it only by IsPlaying turning false.
func (p *Player) watch(gen int) {
	for {
		time.Sleep(pollInterval)
		p.mu.Lock()
		if gen != p.gen || p.stream == nil {
			p.mu.Unlock()
			return
		}
		_, eof := p.count.read()
		finished := eof && p.state == Playing && !p.stream.IsPlaying()
		if finished {
			p.closeLocked()
			p.state = Stopped
		}
		p.mu.Unlock()
		if finished {
			select {
			case p.done <- struct{}{}:
			default:
			}
			return
		}
	}
}

func (p *Player) closeLocked() {
	if p.stream != nil {
		p.stream.Pause()
		p.stream.Close()
		p.stream = nil
	}
	if p.src != nil {
		p.src.Close()
		p.src = nil
	}
}

func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gen++
	p.closeLocked()
	p.state = Stopped
}

func (p *Player) TogglePause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch p.state {
	case Playing:
		p.stream.Pause()
		p.state = Paused
	case Paused:
		p.stream.Play()
		p.state = Playing
	}
}

// Seek moves by delta seconds, clamped to the track. Restarting ffmpeg at the new
// offset is simpler than seeking inside compressed audio.
func (p *Player) Seek(delta float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == Stopped {
		return nil
	}
	target := p.positionLocked() + delta
	if target < 0 {
		target = 0
	}
	if p.duration > 0 && target > p.duration-1 {
		target = p.duration - 1
	}
	paused := p.state == Paused
	if err := p.startAt(target); err != nil {
		return err
	}
	if paused {
		p.stream.Pause()
		p.state = Paused
	}
	return nil
}

func (p *Player) ChangeVolume(delta float64) float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = min(max(p.volume+delta, 0), 1)
	if p.stream != nil {
		p.stream.SetVolume(p.volume)
	}
	return p.volume
}

func (p *Player) Volume() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volume
}

func (p *Player) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Position is the seconds heard so far: bytes pulled minus those still buffered.
func (p *Player) Position() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.positionLocked()
}

func (p *Player) positionLocked() float64 {
	if p.stream == nil {
		return 0
	}
	return p.start + float64(p.heardLocked())/bytesPerSec
}

func (p *Player) heardLocked() int64 {
	n, _ := p.count.read()
	return max(n-int64(p.stream.BufferedSize()), 0)
}

// Samples returns the last count mono samples heard, oldest first, or nil when stopped.
func (p *Player) Samples(count int) []float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stream == nil {
		return nil
	}
	return p.count.frames(p.heardLocked(), count)
}
