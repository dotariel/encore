package library

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const (
	historyFile  = "history.jsonl"
	statsFile    = "stats.json"
	historyLimit = 50000

	OutcomeFull    = "full"
	OutcomeSkip    = "skip"
	OutcomePartial = "partial"

	ByPerson = "person"
	ByAgent  = "agent"
	ByQueue  = "queue"
)

// Listen is one song played, from its start to the moment it ended or was left.
type Listen struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Seconds float64   `json:"seconds"`
	Of      float64   `json:"of"`
	Outcome string    `json:"outcome"`
	By      string    `json:"by"`
	Hour    int       `json:"hour"`
}

// Stat counts a song's listens.
type Stat struct {
	Plays       int        `json:"plays"`
	Full        int        `json:"full"`
	Skips       int        `json:"skips"`
	ByAgent     int        `json:"by_agent"`
	LastPlayed  *time.Time `json:"last_played,omitempty"`
	LastSkipped *time.Time `json:"last_skipped,omitempty"`
}

// Outcome judges a listen of seconds out of a song of length of: full past 90%, a skip when
// left before 30 seconds or a quarter of the song, whichever is later, else partial. A song
// left late says "not now" more than "not this", so it does not count as a skip.
func Outcome(seconds, of float64) string {
	switch {
	case of > 0 && seconds >= 0.9*of:
		return OutcomeFull
	case seconds < max(30, 0.25*of):
		return OutcomeSkip
	}
	return OutcomePartial
}

// RecordListen appends the listen to the history and counts it.
func (l *Library) RecordListen(li Listen) error {
	if li.Outcome == "" {
		li.Outcome = Outcome(li.Seconds, li.Of)
	}
	if li.By == "" {
		li.By = ByPerson
	}
	li.Hour = li.At.Local().Hour()
	return l.locked(func() error {
		// Read the counters first: when they are missing they are rebuilt from the history,
		// which must not yet hold this listen.
		stats := l.statsLocked()
		line, err := json.Marshal(li)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(l.Dir, historyFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		stats[li.ID] = count(stats[li.ID], li)
		return l.writeStats(stats)
	})
}

func count(s Stat, li Listen) Stat {
	at := li.At
	s.Plays++
	s.LastPlayed = &at
	switch li.Outcome {
	case OutcomeFull:
		s.Full++
	case OutcomeSkip:
		s.Skips++
		s.LastSkipped = &at
	}
	if li.By == ByAgent {
		s.ByAgent++
	}
	return s
}

// Stats are the counters per song, rebuilt from the history when the counters are missing.
func (l *Library) Stats() map[string]Stat {
	var stats map[string]Stat
	l.locked(func() error {
		stats = l.statsLocked()
		return nil
	})
	return stats
}

func (l *Library) statsLocked() map[string]Stat {
	stats := map[string]Stat{}
	data, err := os.ReadFile(filepath.Join(l.Dir, statsFile))
	if err == nil && json.Unmarshal(data, &stats) == nil {
		return stats
	}
	stats = map[string]Stat{}
	for _, li := range l.readHistory() {
		stats[li.ID] = count(stats[li.ID], li)
	}
	if len(stats) > 0 {
		l.writeStats(stats)
	}
	return stats
}

func (l *Library) writeStats(stats map[string]Stat) error {
	data, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.Dir, statsFile), data)
}

// History is every listen recorded, oldest first.
func (l *Library) History() []Listen { return l.readHistory() }

func (l *Library) readHistory() []Listen {
	data, err := os.ReadFile(filepath.Join(l.Dir, historyFile))
	if err != nil {
		return nil
	}
	var out []Listen
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var li Listen
		if json.Unmarshal(sc.Bytes(), &li) == nil && li.ID != "" {
			out = append(out, li)
		}
	}
	return out
}

// TrimHistory keeps the newest historyLimit listens; the counters keep the totals.
func (l *Library) TrimHistory() error {
	return l.locked(func() error {
		all := l.readHistory()
		if len(all) <= historyLimit {
			return nil
		}
		var b bytes.Buffer
		for _, li := range all[len(all)-historyLimit:] {
			line, _ := json.Marshal(li)
			b.Write(append(line, '\n'))
		}
		err := writeAtomic(filepath.Join(l.Dir, historyFile), b.Bytes())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
}
