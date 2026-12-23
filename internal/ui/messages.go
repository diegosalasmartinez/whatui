package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/diegosalasmartinez/whatui/internal/ipc"
	"github.com/mattn/go-runewidth"
)

type messagePane struct {
	messages  []ipc.Message
	selected  int // index of the highlighted message
	scrollTop int // index of the first visible rendered line
	focused   bool
	height    int
	width     int
}

func (mp *messagePane) selectUp() {
	if mp.selected > 0 {
		mp.selected--
	}
	mp.scrollToSelected()
}

func (mp *messagePane) selectDown() {
	if mp.selected < len(mp.messages)-1 {
		mp.selected++
	}
	mp.scrollToSelected()
}

func (mp *messagePane) selectTop() {
	mp.selected = 0
	mp.scrollToSelected()
}

func (mp *messagePane) selectBottom() {
	mp.selected = len(mp.messages) - 1
	if mp.selected < 0 {
		mp.selected = 0
	}
	mp.scrollToSelected()
}

// selectedMessage returns the highlighted message, or false if there is none.
func (mp *messagePane) selectedMessage() (ipc.Message, bool) {
	if mp.selected < 0 || mp.selected >= len(mp.messages) {
		return ipc.Message{}, false
	}
	return mp.messages[mp.selected], true
}

func (mp *messagePane) setMessages(msgs []ipc.Message) {
	mp.messages = msgs
	mp.selectBottom()
}

func (mp *messagePane) appendMessage(msg ipc.Message) {
	mp.messages = append(mp.messages, msg)
	mp.selectBottom() // follow the newest message
}

// scrollToSelected nudges the scroll window the minimum amount needed to keep
// the selected message visible, so moving between nearby messages doesn't jump
// the whole view.
func (mp *messagePane) scrollToSelected() {
	if mp.width < 6 || mp.height < 4 {
		return
	}
	innerHeight := mp.height - 2
	lines, msgStart := mp.renderLines()
	if mp.selected < 0 || mp.selected >= len(msgStart) {
		return
	}
	selStart := msgStart[mp.selected]
	selEnd := len(lines)
	if mp.selected+1 < len(msgStart) {
		selEnd = msgStart[mp.selected+1]
	}
	if selStart < mp.scrollTop {
		mp.scrollTop = selStart
	} else if selEnd > mp.scrollTop+innerHeight {
		mp.scrollTop = selEnd - innerHeight
	}
	if max := len(lines) - innerHeight; mp.scrollTop > max {
		mp.scrollTop = max
	}
	if mp.scrollTop < 0 {
		mp.scrollTop = 0
	}
}

// renderLines lays every message out into display lines and returns the lines
// plus the starting line index of each message.
func (mp messagePane) renderLines() (lines []string, msgStart []int) {
	innerWidth := mp.width - 4
	msgStart = make([]int, len(mp.messages))
	for mi, msg := range mp.messages {
		msgStart[mi] = len(lines)
		selected := mi == mp.selected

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
		glyph := ""
		if msg.IsFromMe {
			glyph = tickGlyph(msg.Status)
		}
		if selected {
			// Full-width highlight bar; no gutter, so text never shifts.
			head := sender + "  " + ts
			if glyph != "" {
				head += " " + glyph
			}
			lines = append(lines, styleSelectedMsg.Width(innerWidth).Render(head))
		} else {
			senderStyle := styleFromMe
			if !msg.IsFromMe {
				senderStyle = styleForSender(msg.Sender)
			}
			line := fmt.Sprintf("%s  %s", senderStyle.Render(sender), styleMuted.Render(ts))
			if glyph != "" {
				tickStyle := styleMuted
				if msg.Status == ipc.StatusRead {
					tickStyle = styleReceiptRead
				}
				line += " " + tickStyle.Render(glyph)
			}
			lines = append(lines, line)
		}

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
			lines = append(lines, styleMuted.Render(quoteLine))
		}

		// Word-wrap content, preserving embedded newlines.
		for _, para := range strings.Split(msg.Content, "\n") {
			words := strings.Fields(para)
			if len(words) == 0 {
				lines = append(lines, "")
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
					lines = append(lines, current)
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
				lines = append(lines, current)
			}
		}
		// Affordance: on the selected message, hint what enter will open.
		if selected {
			switch {
			case msg.MediaType != "":
				lines = append(lines, styleMuted.Render("↵ open "+msg.MediaType))
			case firstURL(msg.Content) != "":
				lines = append(lines, styleMuted.Render("↵ open link"))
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
			lines = append(lines, styleMuted.Render(strings.Join(parts, "  ")))
		}
		lines = append(lines, "") // blank line between messages
	}
	return lines, msgStart
}

// tickGlyph maps a delivery status to its check mark: one for sent, two for
// delivered or read (read is colored by the caller).
func tickGlyph(status int) string {
	switch status {
	case ipc.StatusSent:
		return "✓"
	case ipc.StatusDelivered, ipc.StatusRead:
		return "✓✓"
	}
	return ""
}

func (mp messagePane) view() string {
	if mp.width < 6 || mp.height < 4 {
		return ""
	}
	innerHeight := mp.height - 2
	lines, _ := mp.renderLines()
	total := len(lines)

	start := mp.scrollTop
	if max := total - innerHeight; start > max {
		start = max
	}
	if start < 0 {
		start = 0
	}
	end := start + innerHeight
	if end > total {
		end = total
	}

	out := make([]string, innerHeight)
	for i, l := range lines[start:end] {
		out[i] = l
	}

	panel := stylePanel
	if mp.focused {
		panel = stylePanelFocused
	}
	// Width(mp.width-2): with Padding(0,1), lipgloss computes wrapAt = Width - 2.
	// Using mp.width-2 makes wrapAt = mp.width-4 = innerWidth, so our pre-wrapped
	// lines never get double-wrapped by lipgloss (which was causing stray fragment
	// lines in chats with long messages). Total rendered width = Width + border(2) = mp.width.
	return panel.Width(mp.width-2).Height(mp.height-2).Padding(0, 1).Render(strings.Join(out, "\n"))
}
