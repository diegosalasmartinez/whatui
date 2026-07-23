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
	selected int // index of the highlighted message; the view scrolls to keep it visible
	focused  bool
	height   int
	width    int
}

func (mp *messagePane) selectUp() {
	if mp.selected > 0 {
		mp.selected--
	}
}

func (mp *messagePane) selectDown() {
	if mp.selected < len(mp.messages)-1 {
		mp.selected++
	}
}

func (mp *messagePane) selectTop() { mp.selected = 0 }
func (mp *messagePane) selectBottom() {
	mp.selected = len(mp.messages) - 1
	if mp.selected < 0 {
		mp.selected = 0
	}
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

func (mp messagePane) view() string {
	if mp.width < 6 || mp.height < 4 {
		return ""
	}
	innerHeight := mp.height - 2
	innerWidth := mp.width - 4

	// Render all messages into individual lines, tracking where each begins so
	// the view can scroll to keep the selected message on screen.
	var rendered []string
	msgStart := make([]int, len(mp.messages))
	for mi, msg := range mp.messages {
		msgStart[mi] = len(rendered)
		selected := mi == mp.selected

		ts := msg.Timestamp.Format("15:04")
		// Strip ZWJ sequences and skin-tone modifiers, then truncate to fit.
		// Long sender names with emoji ZWJ sequences overflow the panel header
		// and corrupt the layout (same issue as chat list names).
		sender := runewidth.Truncate(stripZWJ(msg.SenderName), innerWidth-11, "")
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
		gutter := "  "
		if selected {
			gutter = "▸ "
		}
		header := gutter + fmt.Sprintf("%s  %s", senderStyle.Render(sender), styleMuted.Render(ts))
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
		// Affordance: on the selected media message, hint how to open it.
		if selected && msg.MediaType != "" {
			rendered = append(rendered, styleMuted.Render("  ↵ open "+msg.MediaType))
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

	// Scroll so the selected message sits roughly centered in the pane.
	start := 0
	if mp.selected >= 0 && mp.selected < len(msgStart) {
		selStart := msgStart[mp.selected]
		selEnd := total
		if mp.selected+1 < len(msgStart) {
			selEnd = msgStart[mp.selected+1]
		}
		start = (selStart+selEnd)/2 - innerHeight/2
	}
	if maxStart := total - innerHeight; start > maxStart {
		start = maxStart
	}
	if start < 0 {
		start = 0
	}
	end := start + innerHeight
	if end > total {
		end = total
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
