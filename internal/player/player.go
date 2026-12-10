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

// decodeFFmpeg streams the file from offset seconds as raw stereo PCM, which is all oto plays.
func decodeFFmpeg(path string, offset float64) (io.ReadCloser, error) {
	cmd := exec.Command("ffmpeg", decodeArgs(path, offset)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting ffmpeg: %w", err)
	}
	return &process{ReadCloser: out, cmd: cmd}, nil
}

func decodeArgs(path string, offset float64) []string {
	return []string{
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.FormatFloat(offset, 'f', 3, 64),
		"-i", path, "-vn",
		"-f", "s16le", "-ac", strconv.Itoa(channels), "-ar", strconv.Itoa(sampleRate), "-",
	}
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

// counter counts the bytes the stream has pulled, to work out the position.
type counter struct {
	mu  sync.Mutex
	r   io.Reader
	n   int64
	eof bool
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.mu.Lock()
	c.n += int64(n)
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

type Player struct {
	mu       sync.Mutex
	sink     sink
	decode   func(path string, offset float64) (io.ReadCloser, error)
	path     string
	duration float64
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

func newPlayer(s sink, decode func(string, float64) (io.ReadCloser, error)) *Player {
	return &Player{sink: s, decode: decode, volume: 1, done: make(chan struct{}, 1)}
}

// Done receives once each time a track plays to its end.
func (p *Player) Done() <-chan struct{} { return p.done }

func (p *Player) Play(path string, duration float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.duration = path, duration
	return p.startAt(0)
}

func (p *Player) startAt(offset float64) error {
	p.closeLocked()
	src, err := p.decode(p.path, offset)
	if err != nil {
		p.state = Stopped
		return err
	}
	p.src = src
	p.count = &counter{r: src}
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
	n, _ := p.count.read()
	heard := n - int64(p.stream.BufferedSize())
	if heard < 0 {
		heard = 0
	}
	return p.start + float64(heard)/bytesPerSec
}
