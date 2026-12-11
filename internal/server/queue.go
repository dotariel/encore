package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

const historyLimit = 100

// queue is the songs a client showed when it asked to play: a source (a playlist name, or
// All songs when empty) narrowed by a filter, in the source's order. It is kept by source
// and filter so a reload can rebuild it.
type queue struct {
	source, filter string
	ids            []string
	index          int
	shuffle        bool
	// history holds the songs played before the current one in shuffle, newest last, for previous.
	history []string
	pick    func(n int) int
}

func newQueue() *queue {
	return &queue{index: -1, pick: rand.IntN}
}

// set replaces the songs and makes id current; id must be among them.
func (q *queue) set(source, filter string, ids []string, id string) error {
	i := slices.Index(ids, id)
	if i < 0 {
		return fmt.Errorf("%s is not in %s", id, sourceName(source))
	}
	q.source, q.filter, q.ids, q.index, q.history = source, filter, ids, i, nil
	return nil
}

// start replaces the songs and makes the first current, or a random one in shuffle.
func (q *queue) start(source string, ids []string) error {
	if len(ids) == 0 {
		return fmt.Errorf("%s has no songs", sourceName(source))
	}
	q.source, q.filter, q.ids, q.history = source, "", ids, nil
	q.index = 0
	if q.shuffle {
		q.index = q.pick(len(ids))
	}
	return nil
}

func (q *queue) current() string {
	if q.index < 0 || q.index >= len(q.ids) {
		return ""
	}
	return q.ids[q.index]
}

// next moves on, wrapping at the end; in shuffle it picks any other song at random.
func (q *queue) next() string {
	n := len(q.ids)
	switch {
	case n == 0:
		return ""
	case q.shuffle && n > 1:
		q.remember()
		i := q.pick(n - 1)
		if i >= q.index {
			i++
		}
		q.index = i
	default:
		q.index = (q.index + 1) % n
	}
	return q.current()
}

// previous goes back through the songs shuffle played, else one place, wrapping.
func (q *queue) previous() string {
	n := len(q.ids)
	if n == 0 {
		return ""
	}
	if q.shuffle && len(q.history) > 0 {
		last := q.history[len(q.history)-1]
		q.history = q.history[:len(q.history)-1]
		q.index = slices.Index(q.ids, last)
		return q.current()
	}
	q.index = (q.index - 1 + n) % n
	return q.current()
}

func (q *queue) remember() {
	if cur := q.current(); cur != "" {
		q.history = append(q.history, cur)
	}
	if len(q.history) > historyLimit {
		q.history = q.history[len(q.history)-historyLimit:]
	}
}

// replace swaps in a reloaded list of songs. When the current song is gone, the song that
// took its place becomes current and replace reports true.
func (q *queue) replace(ids []string) bool {
	cur := q.current()
	q.history = slices.DeleteFunc(q.history, func(id string) bool { return !slices.Contains(ids, id) })
	q.ids = ids
	if i := slices.Index(ids, cur); i >= 0 || cur == "" {
		q.index = i
		return false
	}
	switch {
	case len(ids) == 0:
		q.index = -1
	case q.index >= len(ids):
		q.index = 0
	}
	return true
}

func sourceName(source string) string {
	if source == "" {
		return "All songs"
	}
	return source
}
