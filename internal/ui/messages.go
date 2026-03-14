package ui

import (
	"fmt"
	"strings"

	"github.com/diegosalas/whatui/internal/whatsapp"
)

type messagePane struct {
	messages []whatsapp.Message
	offset   int // scroll offset from bottom
	focused  bool
	height   int
	width    int
}

func (mp *messagePane) scrollUp() {
	if mp.offset < len(mp.messages)-1 {
		mp.offset++
	}
}

func (mp *messagePane) scrollDown() {
	if mp.offset > 0 {
		mp.offset--
	}
}

func (mp *messagePane) top()    { mp.offset = len(mp.messages) - 1 }
func (mp *messagePane) bottom() { mp.offset = 0 }

func (mp *messagePane) setMessages(msgs []whatsapp.Message) {
	mp.messages = msgs
	mp.offset = 0 // auto-scroll to bottom on chat open
}

func (mp *messagePane) appendMessage(msg whatsapp.Message) {
	mp.messages = append(mp.messages, msg)
	if mp.offset == 0 {
		// stay at bottom
	}
}

func (mp messagePane) view() string {
	// Minimum to be drawable
	if mp.width < 6 || mp.height < 4 {
		return ""
	}
	innerHeight := mp.height - 2
	innerWidth := mp.width - 4

	// Collect rendered lines (newest last)
	type line struct{ s string }
	var rendered []line
	for _, msg := range mp.messages {
		ts := msg.Timestamp.Format("15:04")
		sender := "You"
		senderStyle := styleFromMe
		if !msg.IsFromMe {
			sender = msg.Sender
			if idx := strings.Index(sender, "@"); idx != -1 {
				sender = sender[:idx]
			}
			senderStyle = styleSender
		}
		header := fmt.Sprintf("%s  %s", senderStyle.Render(sender), styleMuted.Render(ts))
		rendered = append(rendered, line{header})
		// Word-wrap content
		words := strings.Fields(msg.Content)
		current := ""
		for _, w := range words {
			if len(current)+len(w)+1 > innerWidth {
				rendered = append(rendered, line{current})
				current = w
			} else {
				if current == "" {
					current = w
				} else {
					current += " " + w
				}
			}
		}
		if current != "" {
			rendered = append(rendered, line{current})
		}
		rendered = append(rendered, line{""}) // blank line between messages
	}

	// Apply scroll offset
	total := len(rendered)
	end := total - mp.offset
	if end < 0 {
		end = 0
	}
	start := end - innerHeight
	if start < 0 {
		start = 0
	}
	visible := rendered[start:end]

	lines := make([]string, innerHeight)
	for i, l := range visible {
		lines[i] = l.s
	}

	panel := stylePanel
	if mp.focused {
		panel = stylePanelFocused
	}
	return panel.Width(mp.width - 2).Height(mp.height - 2).Render(strings.Join(lines, "\n"))
}
