package notify

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Notifier fires macOS notifications for watched contacts until the user replies,
// only within the configured active hours window.
type Notifier struct {
	contacts    map[string]bool
	interval    time.Duration
	activeFrom  int // minutes since midnight
	activeUntil int // minutes since midnight; 0 means end-of-day (1440)
	pending     map[string]context.CancelFunc // chatJID → cancel
	mu          sync.Mutex
}

func New(contacts []string, interval time.Duration, activeFrom, activeUntil string) *Notifier {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	c := make(map[string]bool, len(contacts))
	for _, name := range contacts {
		c[strings.ToLower(strings.TrimSpace(name))] = true
	}
	return &Notifier{
		contacts:    c,
		interval:    interval,
		activeFrom:  parseHHMM(activeFrom, 11*60),   // default 11:00
		activeUntil: parseHHMM(activeUntil, 24*60),  // default midnight = end of day
		pending:     make(map[string]context.CancelFunc),
	}
}

// parseHHMM converts "HH:MM" to minutes since midnight. "00:00" is treated as end-of-day (1440).
func parseHHMM(s string, def int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h > 23 || m > 59 {
		return def
	}
	v := h*60 + m
	if v == 0 {
		return 24 * 60 // "00:00" means midnight = end-of-day
	}
	return v
}

func (n *Notifier) inActiveHours() bool {
	now := time.Now()
	cur := now.Hour()*60 + now.Minute()
	return cur >= n.activeFrom && cur < n.activeUntil
}

// OnIncoming starts a reminder loop if senderName matches a watched contact and one isn't already running.
func (n *Notifier) OnIncoming(chatJID, senderName string) {
	if !n.contacts[strings.ToLower(senderName)] {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, exists := n.pending[chatJID]; exists {
		return // already reminding
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.pending[chatJID] = cancel
	go n.remind(ctx, senderName)
}

// OnOutgoing stops any active reminder loop for the given chat.
func (n *Notifier) OnOutgoing(chatJID string) {
	n.mu.Lock()
	cancel, exists := n.pending[chatJID]
	if exists {
		delete(n.pending, chatJID)
	}
	n.mu.Unlock()
	if exists {
		cancel()
	}
}

func (n *Notifier) remind(ctx context.Context, senderName string) {
	// Fire immediately if within active hours.
	if n.inActiveHours() {
		if err := sendNotification(senderName); err != nil {
			log.Printf("notify: %v", err)
		}
	}
	ticker := time.NewTicker(n.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n.inActiveHours() {
				if err := sendNotification(senderName); err != nil {
					log.Printf("notify: %v", err)
				}
			}
		}
	}
}

func sendNotification(name string) error {
	script := fmt.Sprintf(
		`display notification "Don't forget to reply!" with title "%s is waiting 💬" sound name "Ping"`,
		name,
	)
	// afplay bypasses Focus/DND — audio always comes through even when the banner is silenced.
	exec.Command("afplay", "/System/Library/Sounds/Glass.aiff").Run()
	return exec.Command("osascript", "-e", script).Run()
}
