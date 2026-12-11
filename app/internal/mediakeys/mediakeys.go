// Package mediakeys gives the system's media keys (play/pause, next, previous, headphone
// buttons) and its Now Playing display to the playback server while the server runs.
package mediakeys

import (
	"math"
	"time"

	"encore/internal/protocol"
)

// Doer answers a request the way the server does for its clients.
type Doer func(protocol.Request) protocol.Reply

// Command is a media key, or a seek from the Now Playing display.
type Command int

const (
	Play Command = iota
	Pause
	Toggle
	Next
	Previous
	SeekTo
)

// request is what a media key asks the server for. Keys are pressed by the person, so
// the history records them as theirs.
func request(c Command, position float64) protocol.Request {
	r := protocol.Request{From: "person"}
	switch c {
	case Play:
		r.Cmd = protocol.Resume
	case Pause:
		r.Cmd = protocol.Pause
	case Toggle:
		r.Cmd = protocol.Toggle
	case Next:
		r.Cmd = protocol.Next
	case Previous:
		r.Cmd = protocol.Previous
	case SeekTo:
		r.Cmd, r.To = protocol.Seek, &position
	}
	return r
}

// Info is what the Now Playing display shows. The system moves Elapsed along by itself
// while Playing, so it only needs sending again when something else changes.
type Info struct {
	Title, Artist     string
	Duration, Elapsed float64
	Playing           bool
	// Cover is the song's cover art file, or "" to show the encore mark.
	Cover string
}

// Covers finds a song's cover art file, "" when it has none.
type Covers func(id string) string

// drift is how far the position may wander from where the display thinks it is before
// it's corrected, as after a seek.
const drift = 2.0

// tracker decides when the display needs new information.
type tracker struct {
	shown bool
	last  Info
	at    time.Time
}

// Idle is what the display shows while nothing is loaded, so encore holds Now Playing, and
// the play key, from the moment its server starts.
var Idle = Info{Title: "encore", Artist: "Nothing playing"}

// update says what to send for the server's state, and whether the display needs it.
func (t *tracker) update(st protocol.State, cover string, now time.Time) (info Info, publish bool) {
	if st.Song == nil || st.State == protocol.Stopped {
		info = Idle
	} else {
		info = Info{Title: st.Song.Title, Artist: st.Song.Artist, Duration: st.Song.Duration,
			Elapsed: st.Position, Playing: st.State == protocol.Playing, Cover: cover}
	}
	expected := t.last.Elapsed
	if t.last.Playing {
		expected += now.Sub(t.at).Seconds()
	}
	same := t.shown && info.Title == t.last.Title && info.Artist == t.last.Artist &&
		info.Duration == t.last.Duration && info.Playing == t.last.Playing && info.Cover == t.last.Cover &&
		math.Abs(info.Elapsed-expected) < drift
	if same {
		return info, false
	}
	t.shown, t.last, t.at = true, info, now
	return info, true
}
