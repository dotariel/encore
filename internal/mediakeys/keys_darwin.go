package mediakeys

import (
	"fmt"
	"log"
	"time"
	"unsafe"

	"encore/internal/protocol"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Run gives the media keys and the Now Playing display to the server while enabled says
// so, checking once a second, until done closes. macOS calls the key handlers on the main
// thread's run loop, so Run must be called on the main thread, and it runs that loop.
func Run(do Doer, enabled func() bool, done <-chan struct{}) {
	m, err := open()
	if err != nil {
		log.Printf("media keys: %v", err)
		<-done
		return
	}
	go m.follow(do, enabled, done)
	m.runLoopRun()
}

type macos struct {
	sel                        func(string) objc.SEL
	commands, nowPlaying       objc.ID
	keys                       map[string]objc.ID
	title, artist, duration    objc.ID
	elapsed, rate              objc.ID
	mainLoop, commonModes      uintptr
	runLoopRun                 func()
	runLoopStop, runLoopWakeUp func(uintptr)
	runLoopPerformBlock        func(uintptr, uintptr, objc.Block)
	targets                    []target
}

type target struct{ command, token objc.ID }

func open() (*macos, error) {
	mp, err := purego.Dlopen("/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, fmt.Errorf("loading MediaPlayer: %w", err)
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, fmt.Errorf("loading CoreFoundation: %w", err)
	}
	constant := func(lib uintptr, name string) (uintptr, error) {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			return 0, fmt.Errorf("finding %s: %w", name, err)
		}
		return **(**uintptr)(unsafe.Pointer(&p)), nil
	}
	m := &macos{sel: objc.RegisterName}
	var getMain func() uintptr
	purego.RegisterLibFunc(&getMain, cf, "CFRunLoopGetMain")
	purego.RegisterLibFunc(&m.runLoopRun, cf, "CFRunLoopRun")
	purego.RegisterLibFunc(&m.runLoopStop, cf, "CFRunLoopStop")
	purego.RegisterLibFunc(&m.runLoopWakeUp, cf, "CFRunLoopWakeUp")
	purego.RegisterLibFunc(&m.runLoopPerformBlock, cf, "CFRunLoopPerformBlock")
	m.mainLoop = getMain()
	if m.commonModes, err = constant(cf, "kCFRunLoopCommonModes"); err != nil {
		return nil, err
	}
	for name, dst := range map[string]*objc.ID{
		"MPMediaItemPropertyTitle":                    &m.title,
		"MPMediaItemPropertyArtist":                   &m.artist,
		"MPMediaItemPropertyPlaybackDuration":         &m.duration,
		"MPNowPlayingInfoPropertyElapsedPlaybackTime": &m.elapsed,
		"MPNowPlayingInfoPropertyPlaybackRate":        &m.rate,
	} {
		p, err := constant(mp, name)
		if err != nil {
			return nil, err
		}
		*dst = objc.ID(p)
	}
	m.commands = objc.ID(objc.GetClass("MPRemoteCommandCenter")).Send(m.sel("sharedCommandCenter"))
	m.nowPlaying = objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(m.sel("defaultCenter"))
	return m, nil
}

// onMain runs fn on the main thread's run loop, where everything in MediaPlayer is touched.
func (m *macos) onMain(fn func()) {
	block := objc.NewBlock(func(objc.Block) { fn() })
	m.runLoopPerformBlock(m.mainLoop, m.commonModes, block)
	block.Release()
	m.runLoopWakeUp(m.mainLoop)
}

func (m *macos) follow(do Doer, enabled func() bool, done <-chan struct{}) {
	var t tracker
	on := false
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if want := enabled(); want != on {
			on = want
			if on {
				m.onMain(func() { m.register(do) })
			} else {
				t = tracker{}
				m.onMain(m.unregister)
			}
		}
		if on {
			if reply := do(protocol.Request{Cmd: protocol.GetState}); reply.State != nil {
				info, publish, clear := t.update(*reply.State, time.Now())
				switch {
				case publish:
					m.onMain(func() { m.publish(info) })
				case clear:
					m.onMain(m.clear)
				}
			}
		}
		select {
		case <-done:
			m.onMain(func() {
				m.unregister()
				m.runLoopStop(m.mainLoop)
			})
			return
		case <-tick.C:
		}
	}
}

func (m *macos) register(do Doer) {
	handle := func(c Command, position float64) int {
		const success, failed = 0, 200
		log.Printf("media key: %s", request(c, position).Cmd)
		if reply := do(request(c, position)); !reply.OK {
			log.Printf("media key: %s", reply.Error)
			return failed
		}
		return success
	}
	for name, c := range map[string]Command{"playCommand": Play, "pauseCommand": Pause,
		"togglePlayPauseCommand": Toggle, "nextTrackCommand": Next, "previousTrackCommand": Previous} {
		m.add(name, objc.NewBlock(func(objc.Block, objc.ID) int { return handle(c, 0) }))
	}
	m.add("changePlaybackPositionCommand", objc.NewBlock(func(_ objc.Block, event objc.ID) int {
		return handle(SeekTo, objc.Send[float64](event, m.sel("positionTime")))
	}))
}

func (m *macos) add(name string, handler objc.Block) {
	command := m.commands.Send(m.sel(name))
	command.Send(m.sel("setEnabled:"), true)
	token := command.Send(m.sel("addTargetWithHandler:"), handler)
	m.targets = append(m.targets, target{command, token})
}

func (m *macos) unregister() {
	for _, t := range m.targets {
		t.command.Send(m.sel("removeTarget:"), t.token)
		t.command.Send(m.sel("setEnabled:"), false)
	}
	m.targets = nil
	m.clear()
}

func (m *macos) publish(info Info) {
	str := func(s string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(m.sel("stringWithUTF8String:"), s)
	}
	num := func(f float64) objc.ID {
		return objc.Send[objc.ID](objc.ID(objc.GetClass("NSNumber")), m.sel("numberWithDouble:"), f)
	}
	rate, state := 0.0, 2
	if info.Playing {
		rate, state = 1, 1
	}
	d := objc.ID(objc.GetClass("NSMutableDictionary")).Send(m.sel("dictionary"))
	d.Send(m.sel("setObject:forKey:"), str(info.Title), m.title)
	d.Send(m.sel("setObject:forKey:"), str(info.Artist), m.artist)
	d.Send(m.sel("setObject:forKey:"), num(info.Duration), m.duration)
	d.Send(m.sel("setObject:forKey:"), num(info.Elapsed), m.elapsed)
	d.Send(m.sel("setObject:forKey:"), num(rate), m.rate)
	m.nowPlaying.Send(m.sel("setNowPlayingInfo:"), d)
	m.nowPlaying.Send(m.sel("setPlaybackState:"), state)
}

func (m *macos) clear() {
	const stopped = 3
	m.nowPlaying.Send(m.sel("setNowPlayingInfo:"), objc.ID(0))
	m.nowPlaying.Send(m.sel("setPlaybackState:"), stopped)
}
