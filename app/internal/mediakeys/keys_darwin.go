package mediakeys

import (
	_ "embed"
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
func Run(do Doer, enabled func() bool, covers Covers, done <-chan struct{}) {
	m, err := open()
	if err != nil {
		log.Printf("media keys: %v", err)
		<-done
		return
	}
	go m.follow(do, enabled, covers, done)
	m.runLoopRun()
}

type macos struct {
	sel                        func(string) objc.SEL
	commands, nowPlaying       objc.ID
	keys                       map[string]objc.ID
	title, artist, duration    objc.ID
	elapsed, rate, artwork     objc.ID
	marks                      map[bool]objc.ID
	poolPush                   func() uintptr
	poolPop                    func(uintptr)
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
	m := &macos{sel: objc.RegisterName, marks: map[bool]objc.ID{}}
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
		"MPMediaItemPropertyArtwork":                  &m.artwork,
	} {
		p, err := constant(mp, name)
		if err != nil {
			return nil, err
		}
		*dst = objc.ID(p)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return nil, fmt.Errorf("loading AppKit: %w", err)
	}
	libobjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, fmt.Errorf("loading libobjc: %w", err)
	}
	purego.RegisterLibFunc(&m.poolPush, libobjc, "objc_autoreleasePoolPush")
	purego.RegisterLibFunc(&m.poolPop, libobjc, "objc_autoreleasePoolPop")
	m.commands = objc.ID(objc.GetClass("MPRemoteCommandCenter")).Send(m.sel("sharedCommandCenter"))
	m.nowPlaying = objc.ID(objc.GetClass("MPNowPlayingInfoCenter")).Send(m.sel("defaultCenter"))
	return m, nil
}

// onMain runs fn on the main thread's run loop, where everything in MediaPlayer is touched.
func (m *macos) onMain(fn func()) {
	block := objc.NewBlock(func(objc.Block) {
		pool := m.poolPush()
		defer m.poolPop(pool)
		fn()
	})
	m.runLoopPerformBlock(m.mainLoop, m.commonModes, block)
	block.Release()
	m.runLoopWakeUp(m.mainLoop)
}

func (m *macos) follow(do Doer, enabled func() bool, covers Covers, done <-chan struct{}) {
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
				cover := ""
				if reply.State.Song != nil {
					cover = covers(reply.State.Song.ID)
				}
				info, publish, clear := t.update(*reply.State, cover, time.Now())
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
	num := func(f float64) objc.ID {
		return objc.Send[objc.ID](objc.ID(objc.GetClass("NSNumber")), m.sel("numberWithDouble:"), f)
	}
	rate, state := 0.0, 2
	if info.Playing {
		rate, state = 1, 1
	}
	d := objc.ID(objc.GetClass("NSMutableDictionary")).Send(m.sel("dictionary"))
	d.Send(m.sel("setObject:forKey:"), m.str(info.Title), m.title)
	d.Send(m.sel("setObject:forKey:"), m.str(info.Artist), m.artist)
	d.Send(m.sel("setObject:forKey:"), num(info.Duration), m.duration)
	d.Send(m.sel("setObject:forKey:"), num(info.Elapsed), m.elapsed)
	d.Send(m.sel("setObject:forKey:"), num(rate), m.rate)
	if art := m.artworkFor(info.Cover); art != 0 {
		d.Send(m.sel("setObject:forKey:"), art, m.artwork)
		art.Send(m.sel("release"))
	}
	m.nowPlaying.Send(m.sel("setNowPlayingInfo:"), d)
	m.nowPlaying.Send(m.sel("setPlaybackState:"), state)
}

// str makes an NSString, which macOS releases with the run loop's autorelease pool.
func (m *macos) str(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(m.sel("stringWithUTF8String:"), s)
}

// The encore mark, for songs without a cover: light bars for dark mode, dark for light.
// brand/tools/build.py renders both.
var (
	//go:embed mark-dark-mode.png
	markDarkMode []byte
	//go:embed mark-light-mode.png
	markLightMode []byte
)

type cgSize struct{ Width, Height float64 }

// artworkFor wraps a cover file, or the encore mark, as Now Playing artwork. The caller
// releases it.
func (m *macos) artworkFor(cover string) objc.ID {
	var image objc.ID
	if cover != "" {
		image = objc.ID(objc.GetClass("NSImage")).Send(m.sel("alloc")).Send(m.sel("initWithContentsOfFile:"), m.str(cover))
	}
	if image == 0 {
		dark := m.darkMode()
		if m.marks[dark] == 0 {
			png := markLightMode
			if dark {
				png = markDarkMode
			}
			data := objc.ID(objc.GetClass("NSData")).Send(m.sel("dataWithBytes:length:"), unsafe.Pointer(&png[0]), len(png))
			m.marks[dark] = objc.ID(objc.GetClass("NSImage")).Send(m.sel("alloc")).Send(m.sel("initWithData:"), data)
		}
		image = m.marks[dark].Send(m.sel("retain"))
	}
	if image == 0 {
		return 0
	}
	size := objc.Send[cgSize](image, m.sel("size"))
	handler := objc.NewBlock(func(objc.Block, cgSize) objc.ID { return image })
	art := objc.ID(objc.GetClass("MPMediaItemArtwork")).Send(m.sel("alloc")).Send(m.sel("initWithBoundsSize:requestHandler:"), size, handler)
	handler.Release()
	return art
}

// darkMode reports whether macOS is set to dark appearance, read at each publish.
func (m *macos) darkMode() bool {
	defaults := objc.ID(objc.GetClass("NSUserDefaults")).Send(m.sel("standardUserDefaults"))
	style := defaults.Send(m.sel("stringForKey:"), m.str("AppleInterfaceStyle"))
	return style != 0 && objc.Send[bool](style, m.sel("isEqualToString:"), m.str("Dark"))
}

func (m *macos) clear() {
	const stopped = 3
	m.nowPlaying.Send(m.sel("setNowPlayingInfo:"), objc.ID(0))
	m.nowPlaying.Send(m.sel("setPlaybackState:"), stopped)
}
