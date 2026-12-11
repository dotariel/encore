package mediakeys

import (
	"testing"
	"time"

	"encore/internal/protocol"
)

func TestEachKeyAsksTheServerForItsCommandAsThePerson(t *testing.T) {
	cases := []struct {
		key  Command
		want string
	}{
		{Play, protocol.Resume}, {Pause, protocol.Pause}, {Toggle, protocol.Toggle},
		{Next, protocol.Next}, {Previous, protocol.Previous}, {SeekTo, protocol.Seek},
	}

	for _, c := range cases {
		got := request(c.key, 42)
		if got.Cmd != c.want || got.From != "person" {
			t.Errorf("key %d asks %+v, want %s from the person", c.key, got, c.want)
		}
	}
	if to := request(SeekTo, 42).To; to == nil || *to != 42 {
		t.Errorf("seek goes to %v, want 42", to)
	}
}

func TestTheDisplayIsUpdatedOnlyWhenWhatItShowsChanges(t *testing.T) {
	song := &protocol.Song{ID: "a", Artist: "Abba", Title: "Waterloo", Duration: 168}
	playing := func(at float64) protocol.State {
		return protocol.State{State: protocol.Playing, Song: song, Position: at}
	}
	start := time.Now()
	cases := []struct {
		name           string
		state          protocol.State
		cover          string
		after          time.Duration
		publish, clear bool
	}{
		{"a song starts", playing(0), "", 0, true, false},
		{"it plays on as expected", playing(5), "", 5 * time.Second, false, false},
		{"its cover arrives", playing(5.5), "/lib/a.jpg", 5500 * time.Millisecond, true, false},
		{"it's seeked", playing(60), "/lib/a.jpg", 6 * time.Second, true, false},
		{"it's paused", protocol.State{State: protocol.Paused, Song: song, Position: 61}, "/lib/a.jpg", 7 * time.Second, true, false},
		{"it stays paused", protocol.State{State: protocol.Paused, Song: song, Position: 61}, "/lib/a.jpg", 30 * time.Second, false, false},
		{"another song starts", protocol.State{State: protocol.Playing, Song: &protocol.Song{ID: "b", Title: "Call Me", Duration: 210}}, "", 31 * time.Second, true, false},
		{"the music stops", protocol.State{State: protocol.Stopped}, "", 32 * time.Second, false, true},
		{"it stays stopped", protocol.State{State: protocol.Stopped}, "", 40 * time.Second, false, false},
	}
	var tr tracker

	for _, c := range cases {
		info, publish, clear := tr.update(c.state, c.cover, start.Add(c.after))
		if publish != c.publish || clear != c.clear {
			t.Errorf("%s: publish %v clear %v, want %v %v", c.name, publish, clear, c.publish, c.clear)
		}
		if publish && (info.Title != c.state.Song.Title || info.Playing != (c.state.State == protocol.Playing) || info.Cover != c.cover) {
			t.Errorf("%s: shows %+v", c.name, info)
		}
	}
}
