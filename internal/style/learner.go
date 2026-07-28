// Package style learns how the user writes from their own sent messages and
// exposes a profile the AI features use so drafts sound like them. It replaces
// hand-written style rules ("don't use slang") with a profile derived from real
// messages, refreshed on a schedule.
package style

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// minSamples is the fewest sent messages worth learning from; below this the
// profile would be noise, so the learner keeps the neutral baseline instead.
const minSamples = 15

// Extractor turns a sample of sent messages into a style profile.
type Extractor interface {
	ExtractStyle(ctx context.Context, samples []string) (string, error)
}

// SentSource provides the user's most recent sent message texts.
type SentSource interface {
	RecentSentTexts(ctx context.Context, limit int) ([]string, error)
}

// Learner holds the current style profile and refreshes it periodically.
type Learner struct {
	extractor Extractor
	source    SentSource
	path      string // file the profile is persisted to (inspectable by the user)
	interval  time.Duration
	sample    int

	mu      sync.RWMutex
	profile string
}

// NewLearner builds a learner and loads any previously saved profile so the
// style survives a restart without an immediate API call.
func NewLearner(extractor Extractor, source SentSource, path string, interval time.Duration, sample int) *Learner {
	if interval <= 0 {
		interval = 12 * time.Hour
	}
	if sample <= 0 {
		sample = 120
	}
	l := &Learner{extractor: extractor, source: source, path: path, interval: interval, sample: sample}
	if b, err := os.ReadFile(path); err == nil {
		l.profile = strings.TrimSpace(string(b))
	}
	return l
}

// Current returns the learned profile, or "" when none has been learned yet.
func (l *Learner) Current() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.profile
}

// Refresh re-derives the profile from the latest sent messages and persists it.
func (l *Learner) Refresh(ctx context.Context) error {
	samples, err := l.source.RecentSentTexts(ctx, l.sample)
	if err != nil {
		return err
	}
	if len(samples) < minSamples {
		return fmt.Errorf("only %d sent messages, need %d to learn a style", len(samples), minSamples)
	}

	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	profile, err := l.extractor.ExtractStyle(ctx, samples)
	if err != nil {
		return err
	}

	l.mu.Lock()
	l.profile = profile
	l.mu.Unlock()

	if err := os.WriteFile(l.path, []byte(profile+"\n"), 0600); err != nil {
		log.Printf("style: write profile: %v", err)
	}
	return nil
}

// Run refreshes the profile on a schedule until ctx is cancelled. It refreshes
// at startup only when the stored profile is missing or older than the interval,
// so a recently-learned style is not re-derived on every daemon restart.
func (l *Learner) Run(ctx context.Context) {
	if l.stale() {
		if err := l.Refresh(ctx); err != nil {
			log.Printf("style: initial learn skipped: %v", err)
		} else {
			log.Println("style: learned writing profile from recent messages")
		}
	}

	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := l.Refresh(ctx); err != nil {
				log.Printf("style: refresh: %v", err)
			} else {
				log.Println("style: refreshed writing profile")
			}
		}
	}
}

// stale reports whether the persisted profile is missing or past its refresh age.
func (l *Learner) stale() bool {
	info, err := os.Stat(l.path)
	if err != nil {
		return true
	}
	return time.Since(info.ModTime()) > l.interval
}
