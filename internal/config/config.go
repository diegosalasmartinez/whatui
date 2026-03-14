package config

import (
	"os"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Theme    string            `toml:"theme"`
	Keybinds map[string]string `toml:"keybinds"`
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
