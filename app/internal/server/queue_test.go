package server

import (
	"strings"
	"testing"
)

func queueOf(ids ...string) *queue {
	q := newQueue()
	q.ids, q.index = ids, 0
	if len(ids) == 0 {
		q.index = -1
	}
	return q
}

func show(q *queue) string {
	return strings.Join(q.ids, ",") + " @" + q.current()
}

func TestPlayNowPutsTheSongAfterTheCurrentOneAndKeepsWhatWasComing(t *testing.T) {
	cases := []struct {
		name string
		q    *queue
		want string
	}{
		{"an empty queue", newQueue(), "x @x"},
		{"while a song plays", queueOf("a", "b", "c"), "a,x,b,c @x"},
		{"after the last song ended", func() *queue { q := queueOf("a"); q.next(); return q }(), "a,x @x"},
	}

	for _, c := range cases {
		c.q.playNow("x")
		if got := show(c.q); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestTheQueueEndsAfterItsLastSongInsteadOfWrapping(t *testing.T) {
	q := queueOf("a", "b")

	second, after := q.next(), q.next()
	again := q.next()
	q.add("c")
	resumed := q.startable()

	if second != "b" || after != "" || again != "" || resumed != "c" {
		t.Errorf("next %q, past the end %q %q, after adding %q", second, after, again, resumed)
	}
}

func TestAddAppendsAndAStoppedQueueStartsAtItsFirstSong(t *testing.T) {
	q := newQueue()

	q.add("a")
	q.add("b")
	first := q.startable()

	if first != "a" || show(q) != "a,b @a" {
		t.Errorf("starts at %q, queue %s", first, show(q))
	}
}

func TestPreviousStepsBackAndStaysOnTheFirst(t *testing.T) {
	q := queueOf("a", "b", "c")
	q.next()
	q.next()

	back, first, stays := q.previous(), q.previous(), q.previous()

	if back != "b" || first != "a" || stays != "a" {
		t.Errorf("previous %q %q %q", back, first, stays)
	}
}

func TestReplaceMakesAListTheWholeQueue(t *testing.T) {
	q := queueOf("a", "b")

	q.replace([]string{"x", "y"})

	if show(q) != "x,y @x" {
		t.Errorf("queue %s", show(q))
	}
}

func TestRemoveMoveAndClearOnlyTouchComingSongs(t *testing.T) {
	q := queueOf("a", "b", "c", "d", "e")
	q.next()

	q.remove("a")
	q.remove("c")
	q.move("e", -1)
	moved := show(q)
	q.move("e", -5)
	clamped := show(q)
	q.remove("")

	if moved != "a,b,e,d @b" || clamped != "a,b,e,d @b" || show(q) != "a,b @b" {
		t.Errorf("after remove and move %s, clamped %s, cleared %s", moved, clamped, show(q))
	}
}

func TestShuffleMixesOnlyTheComingSongs(t *testing.T) {
	q := queueOf("a", "b", "c", "d")
	q.pick = func(n int) int { return 0 }

	q.setShuffle(true)

	if q.ids[0] != "a" || q.current() != "a" || show(q) == "a,b,c,d @a" {
		t.Errorf("shuffled %s", show(q))
	}
}

func TestKeepDropsDeletedSongsAndMovesOnFromADeletedCurrentOne(t *testing.T) {
	cases := []struct {
		name, gone string
		played     int
		want       string
		dropped    bool
	}{
		{"a played song", "a", 1, "b,c @b", false},
		{"a coming song", "c", 1, "a,b @b", false},
		{"the current song", "b", 1, "a,c @c", true},
		{"the last song while current", "c", 2, "a,b @", true},
	}

	for _, c := range cases {
		q := queueOf("a", "b", "c")
		for range c.played {
			q.next()
		}
		dropped := q.keep(func(id string) bool { return id != c.gone })
		if show(q) != c.want || dropped != c.dropped {
			t.Errorf("%s: %s dropped %v, want %s %v", c.name, show(q), dropped, c.want, c.dropped)
		}
	}
}
