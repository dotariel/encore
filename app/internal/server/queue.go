package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

const historyLimit = 100

// queue is the songs a client showed when it asked to play: a source (a playlist name, or
// All songs when empty) narrowed by a filter, in the source's order. It is kept by source
// and filter so a reload can rebuild it. Songs in upNext play before the queue goes on,
// from wherever it was.
type queue struct {
	source, filter string
	ids            []string
	// index is the place in ids; cur is the song playing, which differs while upNext plays.
	index   int
	cur     string
	upNext  []string
	shuffle bool
	// history holds the songs played before the current one, newest last, for previous.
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
	q.source, q.filter, q.ids, q.index, q.cur, q.history = source, filter, ids, i, id, nil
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
	q.cur = ids[q.index]
	return nil
}

func (q *queue) current() string { return q.cur }

// next plays the first song of upNext if any, else moves on through the queue, wrapping at
// the end; in shuffle it picks any other song at random.
func (q *queue) next() string {
	q.remember()
	if len(q.upNext) > 0 {
		q.cur, q.upNext = q.upNext[0], q.upNext[1:]
		return q.cur
	}
	n := len(q.ids)
	switch {
	case n == 0:
		q.cur = ""
		return ""
	case q.shuffle && n > 1:
		i := q.pick(n - 1)
		if i >= q.index {
			i++
		}
		q.index = i
	default:
		q.index = (q.index + 1) % n
	}
	q.cur = q.ids[q.index]
	return q.cur
}

// previous goes back through the songs played, else one place in the queue, wrapping.
func (q *queue) previous() string {
	if len(q.history) > 0 {
		q.cur = q.history[len(q.history)-1]
		q.history = q.history[:len(q.history)-1]
		if i := slices.Index(q.ids, q.cur); i >= 0 {
			q.index = i
		}
		return q.cur
	}
	n := len(q.ids)
	if n == 0 {
		return ""
	}
	q.index = (q.index - 1 + n) % n
	q.cur = q.ids[q.index]
	return q.cur
}

func (q *queue) remember() {
	if q.cur != "" {
		q.history = append(q.history, q.cur)
	}
	if len(q.history) > historyLimit {
		q.history = q.history[len(q.history)-historyLimit:]
	}
}

func (q *queue) enqueue(id string) { q.upNext = append(q.upNext, id) }

// dequeue removes id's first place in upNext, or every song when id is empty.
func (q *queue) dequeue(id string) {
	if id == "" {
		q.upNext = nil
		return
	}
	if i := slices.Index(q.upNext, id); i >= 0 {
		q.upNext = slices.Delete(q.upNext, i, i+1)
	}
}

// replace swaps in a reloaded list of songs, dropping songs no longer in the library from
// upNext and the history. When the current song is gone, the next in upNext, or the song
// that took its place in the queue, becomes current and replace reports true.
func (q *queue) replace(ids []string, exists func(id string) bool) bool {
	gone := func(id string) bool { return !exists(id) }
	q.upNext = slices.DeleteFunc(q.upNext, gone)
	q.history = slices.DeleteFunc(q.history, gone)
	q.ids = ids
	if q.cur == "" {
		q.index = min(q.index, len(ids)-1)
		return false
	}
	if exists(q.cur) {
		if i := slices.Index(ids, q.cur); i >= 0 {
			q.index = i
		} else {
			q.index = min(q.index, len(ids)-1)
		}
		return false
	}
	if len(q.upNext) > 0 {
		q.cur, q.upNext = q.upNext[0], q.upNext[1:]
		return true
	}
	switch {
	case len(ids) == 0:
		q.index, q.cur = -1, ""
		return true
	case q.index >= len(ids) || q.index < 0:
		q.index = 0
	}
	q.cur = ids[q.index]
	return true
}

func sourceName(source string) string {
	if source == "" {
		return "All songs"
	}
	return source
}
