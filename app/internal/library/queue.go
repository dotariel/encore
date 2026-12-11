package library

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const queueFile = "queue.json"

// SavedQueue is the play queue as the server keeps it between runs: the songs and the
// current one's place.
type SavedQueue struct {
	IDs   []string `json:"ids"`
	Index int      `json:"index"`
}

// Queue is the saved play queue, empty when there is none.
func (l *Library) Queue() SavedQueue {
	q := SavedQueue{Index: -1}
	data, err := os.ReadFile(filepath.Join(l.Dir, queueFile))
	if err != nil {
		return q
	}
	if json.Unmarshal(data, &q) != nil {
		return SavedQueue{Index: -1}
	}
	return q
}

// SaveQueue keeps the play queue for the next server.
func (l *Library) SaveQueue(q SavedQueue) error {
	data, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.Dir, queueFile), data)
}
