package config

import (
	"os"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Theme         string              `toml:"theme"`
	Keybinds      map[string]string   `toml:"keybinds"`
	Notifications NotificationsConfig `toml:"notifications"`
}

type NotificationsConfig struct {
	Contacts        []string `toml:"contacts"`
	IntervalMinutes int      `toml:"interval_minutes"`
	ActiveFrom      string   `toml:"active_from"`  // "HH:MM", e.g. "11:00"
	ActiveUntil     string   `toml:"active_until"` // "HH:MM", e.g. "00:00" = midnight
}

var defaults = Config{
	Theme:    "dark",
	Keybinds: map[string]string{},
}

func Load(path string) (Config, error) {
	cfg := defaults
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	defer f.Close()
	_, err = toml.NewDecoder(f).Decode(&cfg)
	return cfg, err
}
