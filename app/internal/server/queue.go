package server

import (
	"math/rand/v2"
	"slices"

	"encore/internal/library"
)

// queue is the songs the person or an agent asked for, in play order: those already played,
// the current one at index, then the ones to come. It starts empty, and nothing plays that
// wasn't put in it: when its last song ends, the music stops.
type queue struct {
	ids []string
	// index is the current song's place: -1 before the first, len(ids) once the last ended.
	index   int
	shuffle bool
	pick    func(n int) int
}

func newQueue() *queue {
	return &queue{index: -1, pick: rand.IntN}
}

// loadQueue is the queue the library kept, without the songs deleted since.
func loadQueue(lib *library.Library) *queue {
	q := newQueue()
	saved := lib.Queue()
	q.ids, q.index = saved.IDs, min(max(saved.Index, -1), len(saved.IDs))
	q.keep(lib.Has)
	return q
}

// current is the song at index, "" when there is none.
func (q *queue) current() string {
	if q.index < 0 || q.index >= len(q.ids) {
		return ""
	}
	return q.ids[q.index]
}

// coming are the songs after the current one.
func (q *queue) coming() []string {
	return q.ids[min(q.index+1, len(q.ids)):]
}

// playNow puts id right after the current song and makes it current, so what was coming
// still follows it.
func (q *queue) playNow(id string) {
	at := min(q.index+1, len(q.ids))
	q.ids = slices.Insert(q.ids, at, id)
	q.index = at
}

// add puts id at the end.
func (q *queue) add(id string) { q.ids = append(q.ids, id) }

// replace makes ids the whole queue, the first current; in shuffle, in random order.
func (q *queue) replace(ids []string) {
	q.ids, q.index = slices.Clone(ids), 0
	if q.shuffle {
		q.mix(q.ids)
	}
	if len(q.ids) == 0 {
		q.index = -1
	}
}

// startAt makes id current, at its first place in the queue; it reports false when id isn't
// in it.
func (q *queue) startAt(id string) bool {
	i := slices.Index(q.ids, id)
	if i < 0 {
		return false
	}
	q.index = i
	return true
}

// startable makes the first song not yet played current, for play on a stopped queue: the
// current song again, else the next one. It reports "" when nothing is left.
func (q *queue) startable() string {
	if q.index < 0 && len(q.ids) > 0 {
		q.index = 0
	}
	return q.current()
}

// next moves on to the following song, or past the end: then it reports "".
func (q *queue) next() string {
	q.index = min(q.index+1, len(q.ids))
	return q.current()
}

// previous moves back a song, staying on the first.
func (q *queue) previous() string {
	if q.index > 0 {
		q.index = min(q.index-1, len(q.ids)-1)
	}
	return q.current()
}

// remove takes the first coming occurrence of id out of the queue, or every coming song when
// id is empty.
func (q *queue) remove(id string) {
	from := min(q.index+1, len(q.ids))
	if id == "" {
		q.ids = q.ids[:from]
		return
	}
	if i := slices.Index(q.ids[from:], id); i >= 0 {
		q.ids = slices.Delete(q.ids, from+i, from+i+1)
	}
}

// move shifts the first coming occurrence of id by places, staying among the coming songs.
func (q *queue) move(id string, by int) {
	from := min(q.index+1, len(q.ids))
	i := slices.Index(q.ids[from:], id)
	if i < 0 {
		return
	}
	to := max(0, min(i+by, len(q.ids)-from-1))
	coming := q.ids[from:]
	song := coming[i]
	coming = slices.Delete(coming, i, i+1)
	q.ids = append(q.ids[:from], slices.Insert(coming, to, song)...)
}

// setShuffle turns shuffle on or off; turning it on mixes the coming songs.
func (q *queue) setShuffle(on bool) {
	q.shuffle = on
	if on {
		q.mix(q.coming())
	}
}

func (q *queue) mix(ids []string) {
	for i := len(ids) - 1; i > 0; i-- {
		j := q.pick(i + 1)
		ids[i], ids[j] = ids[j], ids[i]
	}
}

// keep drops songs no longer in the library, keeping the current one's place. It reports
// whether the current song was dropped; the one after it is then current.
func (q *queue) keep(exists func(id string) bool) bool {
	cur := q.current()
	var kept []string
	index := q.index
	for i, id := range q.ids {
		if exists(id) {
			kept = append(kept, id)
		} else if i < q.index {
			index--
		}
	}
	q.ids, q.index = kept, min(max(index, -1), len(kept))
	if q.index < 0 && cur != "" {
		q.index = 0
	}
	return cur != "" && !exists(cur)
}
