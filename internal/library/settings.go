package library

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const settingsFile = "settings.json"

// Settings are the player's choices kept between runs. The TUI writes the theme and the
// server the volume, so each changes only its own field through UpdateSettings.
type Settings struct {
	Theme  string   `json:"theme,omitempty"`
	Volume *float64 `json:"volume,omitempty"`
	// Level and Captions are on unless set false.
	Level    *bool `json:"level,omitempty"`
	Captions *bool `json:"captions,omitempty"`
}

func (s Settings) LevelOn() bool { return s.Level == nil || *s.Level }

func (s Settings) CaptionsOn() bool { return s.Captions == nil || *s.Captions }

// Settings reads the saved settings; a missing or unreadable file is the defaults.
func (l *Library) Settings() Settings {
	var s Settings
	data, err := os.ReadFile(filepath.Join(l.Dir, settingsFile))
	if err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// UpdateSettings reads the saved settings, applies change and writes them back.
func (l *Library) UpdateSettings(change func(*Settings)) error {
	s := l.Settings()
	change(&s)
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.Dir, settingsFile), data)
}
