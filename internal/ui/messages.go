package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/diegosalas/whatui/internal/ipc"
	"github.com/mattn/go-runewidth"
)

type messagePane struct {
	messages []ipc.Message
	offset   int // lines scrolled up from the bottom
	focused  bool
	height   int
	width    int
}

func (mp *messagePane) scrollUp() {
	mp.offset++ // view() clamps to valid range
}

func (mp *messagePane) scrollDown() {
	if mp.offset > 0 {
		mp.offset--
	}
}

func (mp *messagePane) top() { mp.offset = 1 << 30 } // large sentinel; view() clamps to actual max
func (mp *messagePane) bottom() { mp.offset = 0 }

func (mp *messagePane) setMessages(msgs []ipc.Message) {
	mp.messages = msgs
	mp.offset = 0
}

func (mp *messagePane) appendMessage(msg ipc.Message) {
	mp.messages = append(mp.messages, msg)
}

func (mp messagePane) view() string {
	if mp.width < 6 || mp.height < 4 {
		return ""
	}
	innerHeight := mp.height - 2
	innerWidth := mp.width - 4

	// Render all messages into individual lines.
	var rendered []string
	for _, msg := range mp.messages {
		ts := msg.Timestamp.Format("15:04")
		// Strip ZWJ sequences and skin-tone modifiers, then truncate to fit.
		// Long sender names with emoji ZWJ sequences overflow the panel header
		// and corrupt the layout (same issue as chat list names).
		sender := runewidth.Truncate(stripZWJ(msg.SenderName), innerWidth-9, "")
		if sender == "" {
			if msg.IsFromMe {
				sender = "You"
			} else if i := strings.Index(msg.Sender, "@"); i > 0 {
				sender = msg.Sender[:i]
			} else {
				sender = msg.Sender
			}
		}
		var senderStyle lipgloss.Style
		if msg.IsFromMe {
			senderStyle = styleFromMe
		} else {
			senderStyle = styleForSender(msg.Sender)
		}
		header := fmt.Sprintf("%s  %s", senderStyle.Render(sender), styleMuted.Render(ts))
		rendered = append(rendered, header)

		// Quote block: one line showing the replied-to sender and a text preview.
		if msg.QuotedContent != "" {
			quoteName := runewidth.Truncate(stripZWJ(msg.QuotedSender), 20, "")
			firstLine := msg.QuotedContent
			if i := strings.IndexByte(msg.QuotedContent, '\n'); i >= 0 {
				firstLine = msg.QuotedContent[:i]
			}
			available := innerWidth - 2 // subtract "▎ " prefix width
			if quoteName != "" {
				available -= runewidth.StringWidth(quoteName) + 2 // "name: "
			}
			if available < 4 {
				available = 4
			}
			preview := runewidth.Truncate(stripZWJ(firstLine), available, "…")
			quoteLine := "▎ "
			if quoteName != "" {
				quoteLine += quoteName + ": "
			}
			quoteLine += preview
			rendered = append(rendered, styleMuted.Render(quoteLine))
		}

		// Word-wrap content, preserving embedded newlines.
		for _, para := range strings.Split(msg.Content, "\n") {
			words := strings.Fields(para)
			if len(words) == 0 {
				rendered = append(rendered, "")
				continue
			}
			current := ""
			currentWidth := 0
			for _, w := range words {
				// Strip before display: prevents box chars (□) from standalone
				// skin-tone modifiers or ZWJ combiners the terminal can't render.
				display := runewidth.Truncate(stripZWJ(w), innerWidth, "")
				ww := runewidth.StringWidth(display)
				if currentWidth > 0 && currentWidth+1+ww > innerWidth {
					rendered = append(rendered, current)
					current = display
					currentWidth = ww
				} else if current == "" {
					current = display
					currentWidth = ww
				} else {
					current += " " + display
					currentWidth += 1 + ww
				}
			}
			if current != "" {
				rendered = append(rendered, current)
			}
		}
		if len(msg.Reactions) > 0 {
			// Merge counts under the stripped emoji key (skin variants → base form).
			stripped := make(map[string]int, len(msg.Reactions))
			for e, n := range msg.Reactions {
				stripped[stripZWJ(e)] += n
			}
			emojis := make([]string, 0, len(stripped))
			for e := range stripped {
				emojis = append(emojis, e)
			}
			sort.Strings(emojis)
			parts := make([]string, 0, len(emojis))
			for _, e := range emojis {
				parts = append(parts, fmt.Sprintf("%s %d", e, stripped[e]))
			}
			rendered = append(rendered, styleMuted.Render(strings.Join(parts, "  ")))
		}
		rendered = append(rendered, "") // blank line between messages
	}

	total := len(rendered)

	// Clamp offset so we can't scroll past the first line.
	maxOffset := total - innerHeight
	if maxOffset < 0 {
		maxOffset = 0
	}
	offset := mp.offset
	if offset > maxOffset {
		offset = maxOffset
	}

	end := total - offset
	if end > total {
		end = total
	}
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
		lines[i] = l
	}

	panel := stylePanel
	if mp.focused {
		panel = stylePanelFocused
	}
	// Width(mp.width-2): with Padding(0,1), lipgloss computes wrapAt = Width - 2.
	// Using mp.width-2 makes wrapAt = mp.width-4 = innerWidth, so our pre-wrapped
	// lines never get double-wrapped by lipgloss (which was causing stray fragment
	// lines in chats with long messages). Total rendered width = Width + border(2) = mp.width.
	return panel.Width(mp.width - 2).Height(mp.height - 2).Padding(0, 1).Render(strings.Join(lines, "\n"))
}
