package config

import (
	"os"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Theme         string              `toml:"theme"`
	Keybinds      map[string]string   `toml:"keybinds"`
	Notifications NotificationsConfig `toml:"notifications"`
	AutoReplies   []AutoReplyRule     `toml:"auto_reply"`
	AI            AIConfig            `toml:"ai"`
	Voice         VoiceConfig         `toml:"voice"`
	Style         StyleConfig         `toml:"style"`
	Presence      PresenceConfig      `toml:"presence"`
}

// PresenceConfig controls the bidirectional read-receipt and presence signals.
// Both are reciprocal on WhatsApp: sharing your own is what lets you see the
// other person's, so turning these off also hides theirs from you.
type PresenceConfig struct {
	SendReadReceipts bool `toml:"send_read_receipts"` // send blue ticks when you open a chat
	SharePresence    bool `toml:"share_presence"`     // broadcast your online/typing state
}

// StyleConfig configures the writing-style learner: the daemon periodically
// derives a profile of how the user writes from their own sent messages and
// feeds it to the AI features so drafts sound like them. Requires AI to be
// enabled. On by default; set enabled = false to turn it off.
type StyleConfig struct {
	Enabled       bool `toml:"enabled"`
	IntervalHours int  `toml:"interval_hours"` // how often to refresh; 0 uses the default (12)
	SampleSize    int  `toml:"sample_size"`    // sent messages to analyze; 0 uses the default (120)
}

// VoiceConfig configures voice input (whisper.cpp transcription). If Model is
// empty the daemon falls back to ~/.whatui/ggml-base.bin; voice is disabled when
// neither exists.
type VoiceConfig struct {
	Model    string `toml:"model"`    // path to a whisper.cpp ggml model
	Binary   string `toml:"binary"`   // whisper-cli path; optional
	Language string `toml:"language"` // language code or "auto"; optional
}

// AIConfig configures the optional AI reply-drafting feature. The API key is
// never stored here — it comes from the ANTHROPIC_API_KEY env var or the
// ~/.whatui/.anthropic_key file.
type AIConfig struct {
	Model string `toml:"model"` // optional; empty uses the default (claude-haiku-4-5)
}

// AutoReplyRule fires an automatic reply when a message from Contact contains
// any of the Triggers (case-insensitive substring match).
type AutoReplyRule struct {
	Contact  string   `toml:"contact"`  // display name, case-insensitive
	Triggers []string `toml:"triggers"` // any match fires the reply
	Response string   `toml:"response"`
}

type NotificationsConfig struct {
	Contacts        []string `toml:"contacts"`
	IntervalMinutes int      `toml:"interval_minutes"`
	ActiveFrom      string   `toml:"active_from"`    // "HH:MM", e.g. "11:00"
	ActiveUntil     string   `toml:"active_until"`   // "HH:MM", e.g. "00:00" = midnight
	AutoWatchTop    int      `toml:"auto_watch_top"` // also watch the N most-messaged direct contacts; 0 disables
}

var defaults = Config{
	Theme:         "dark",
	Keybinds:      map[string]string{},
	Style:         StyleConfig{Enabled: true},
	Notifications: NotificationsConfig{AutoWatchTop: 5},
	Presence:      PresenceConfig{SendReadReceipts: true, SharePresence: true},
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
