package library

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Features are what a song sounds like, measured from its audio. V is the analysis version
// that measured them, so a newer pass knows which songs to measure again.
type Features struct {
	V             int     `json:"v"`
	BPM           int     `json:"bpm,omitempty"`
	BPMConfidence float64 `json:"bpm_confidence,omitempty"`
	Energy        float64 `json:"energy"`
	LRA           float64 `json:"lra"`
	Brightness    float64 `json:"brightness"`
	Key           string  `json:"key,omitempty"`
	Mode          string  `json:"mode,omitempty"`
	KeyConfidence float64 `json:"key_confidence,omitempty"`
	Intro         float64 `json:"intro"`
	// Instrumental is nil until LRCLIB has answered for the song.
	Instrumental *bool `json:"instrumental,omitempty"`
}

const (
	maxTags        = 20
	maxDescription = 200
	lockFile       = ".lock"
)

// locked runs fn holding an exclusive lock on the library, so a read, change and write by
// one process never interleaves with another's.
func (l *Library) locked(fn func() error) error {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(l.Dir, lockFile), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("locking the library: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

// UpdateTrack reads a song's metadata, applies change and writes it back under the
// library lock, so two clients changing the same song lose nothing.
func (l *Library) UpdateTrack(id string, change func(*Track) error) (Track, error) {
	var t Track
	err := l.locked(func() error {
		var err error
		if t, err = l.Get(id); err != nil {
			return err
		}
		if err := change(&t); err != nil {
			return err
		}
		return l.writeMeta(t)
	})
	return t, err
}

// AvoidPrefix marks a tag that keeps a song away from an activity: a song tagged
// "not:debugging" is left out whenever songs tagged "debugging" are asked for.
const AvoidPrefix = "not:"

// NormalizeTag lowercases a tag and joins its words with "-", keeping an avoid tag's prefix;
// it is empty when nothing is left.
func NormalizeTag(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(tag), "+"), "#")))
	if rest, ok := strings.CutPrefix(tag, AvoidPrefix); ok {
		if rest = NormalizeTag(rest); rest == "" || strings.HasPrefix(rest, AvoidPrefix) {
			return ""
		}
		return AvoidPrefix + rest
	}
	return strings.Join(strings.Fields(tag), "-")
}

// opposite is the avoid tag for a tag, and the tag for an avoid tag.
func opposite(tag string) string {
	if rest, ok := strings.CutPrefix(tag, AvoidPrefix); ok {
		return rest
	}
	return AvoidPrefix + tag
}

// Retag adds and removes tags, keeping them sorted and at most maxTags. A tag and its avoid
// tag can't both stand: adding one drops the other.
func Retag(tags, add, remove []string) ([]string, error) {
	out := slices.Clone(tags)
	for _, r := range remove {
		out = slices.DeleteFunc(out, func(t string) bool { return t == NormalizeTag(r) })
	}
	for _, a := range add {
		n := NormalizeTag(a)
		if n == "" {
			continue
		}
		out = slices.DeleteFunc(out, func(t string) bool { return t == opposite(n) })
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if len(out) > maxTags {
		return tags, fmt.Errorf("a song takes at most %d tags", maxTags)
	}
	slices.Sort(out)
	return out, nil
}

// SetDescription checks a description's length.
func SetDescription(t *Track, text string) error {
	text = strings.Join(strings.Fields(text), " ")
	if len([]rune(text)) > maxDescription {
		return fmt.Errorf("a description takes at most %d characters", maxDescription)
	}
	t.Description = text
	return nil
}

// HasTag reports whether t carries tag.
func (t Track) HasTag(tag string) bool { return slices.Contains(t.Tags, NormalizeTag(tag)) }

// Avoids reports whether t is kept away from tag's activity.
func (t Track) Avoids(tag string) bool {
	n := NormalizeTag(tag)
	return n != "" && !strings.HasPrefix(n, AvoidPrefix) && slices.Contains(t.Tags, AvoidPrefix+n)
}

// IsInstrumental is the song's instrumental flag: an "instrumental" or "vocals" tag wins
// over the measure, which may not be known (ok false).
func (t Track) IsInstrumental() (instrumental, ok bool) {
	switch {
	case t.HasTag("instrumental"):
		return true, true
	case t.HasTag("vocals"):
		return false, true
	case t.Analysis != nil && t.Analysis.Instrumental != nil:
		return *t.Analysis.Instrumental, true
	}
	return false, false
}
