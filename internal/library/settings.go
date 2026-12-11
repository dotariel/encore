package library

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const settingsFile = "settings.json"

// Settings are the player's choices kept between runs.
type Settings struct {
	Theme string `json:"theme,omitempty"`
}

// Settings reads the saved settings; a missing or unreadable file is the defaults.
func (l *Library) Settings() Settings {
	var s Settings
	data, err := os.ReadFile(filepath.Join(l.Dir, settingsFile))
	if err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (l *Library) SaveSettings(s Settings) error {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.Dir, settingsFile), data)
}
