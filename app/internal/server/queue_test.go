package server

import (
	"slices"
	"strings"
	"testing"
)

func abcd(t *testing.T) *queue {
	q := newQueue()
	if err := q.set("", "", []string{"a", "b", "c", "d"}, "b"); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestQueueNextAndPreviousWrapAroundBothEnds(t *testing.T) {
	q := abcd(t)

	got := []string{q.next(), q.next(), q.next(), q.previous(), q.previous()}

	if strings.Join(got, ",") != "c,d,a,d,c" {
		t.Errorf("walked %v, want c,d,a,d,c", got)
	}
}

func TestQueueRefusesASongItDoesNotHold(t *testing.T) {
	q := newQueue()

	err := q.set("Party", "", []string{"a"}, "z")

	if err == nil || err.Error() != "z is not in Party" {
		t.Errorf("err = %v", err)
	}
}

func TestShuffleNeverRepeatsAndPreviousRetracesIt(t *testing.T) {
	q := abcd(t)
	q.shuffle = true
	var played []string
	for range 50 {
		before := q.current()
		played = append(played, q.next())
		if q.current() == before {
			t.Fatalf("shuffle repeated %s", before)
		}
	}

	back := []string{q.previous(), q.previous()}

	if back[0] != played[len(played)-2] || back[1] != played[len(played)-3] {
		t.Errorf("previous went to %v, want %v then %v", back, played[len(played)-2], played[len(played)-3])
	}
}

func TestStartPlaysTheFirstSongOrARandomOneInShuffle(t *testing.T) {
	q := newQueue()
	q.start("Mix", []string{"a", "b", "c"})
	first := q.current()
	q.shuffle = true
	q.pick = func(n int) int { return n - 1 }
	q.start("Mix", []string{"a", "b", "c"})

	if first != "a" || q.current() != "c" {
		t.Errorf("start = %s, shuffled start = %s", first, q.current())
	}
	if err := q.start("Mix", nil); err == nil || err.Error() != "Mix has no songs" {
		t.Errorf("empty start err = %v", err)
	}
}

func TestReplaceKeepsTheCurrentSongOrMovesToTheOneInItsPlace(t *testing.T) {
	testCases := []struct {
		ids      []string
		current  string
		replaced bool
	}{
		{[]string{"a", "b", "c", "d", "e"}, "b", false},
		{[]string{"a", "c", "d"}, "c", true},
		{[]string{"a"}, "a", true},
		{nil, "", true},
	}

	for _, tc := range testCases {
		q := abcd(t)
		ids := tc.ids
		replaced := q.replace(ids, func(id string) bool { return slices.Contains(ids, id) })
		if replaced != tc.replaced || q.current() != tc.current {
			t.Errorf("replace(%v) = %v, current %q; want %v, %q", tc.ids, replaced, q.current(), tc.replaced, tc.current)
		}
	}
}

func TestUpNextPlaysFirstThenTheQueueGoesOnFromWhereItWas(t *testing.T) {
	q := abcd(t)
	q.enqueue("d")
	q.enqueue("a")
	q.enqueue("c")
	q.dequeue("c")

	got := []string{q.next(), q.next(), q.next(), q.previous(), q.previous()}

	if strings.Join(got, ",") != "d,a,c,a,d" {
		t.Errorf("walked %v, want d,a then c after b, and back through a,d", got)
	}
}

func TestReplaceDropsDeletedSongsFromUpNextAndPlaysItNext(t *testing.T) {
	q := abcd(t)
	q.enqueue("x")
	q.enqueue("d")
	library := []string{"a", "c", "d"}

	replaced := q.replace(library, func(id string) bool { return slices.Contains(library, id) })

	if !replaced || q.current() != "d" || len(q.upNext) != 0 {
		t.Errorf("replaced %v current %q upNext %v", replaced, q.current(), q.upNext)
	}
}
