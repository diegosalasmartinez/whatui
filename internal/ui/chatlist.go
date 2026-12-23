package ui

import (
	"strings"

	"github.com/diegosalasmartinez/whatui/internal/ipc"
	"github.com/mattn/go-runewidth"
)

type chatList struct {
	chats     []ipc.Chat
	cursor    int
	query     string          // active filter; empty = show all
	unread    map[string]bool // chat JID → has unread messages
	reminders map[string]bool // chat JID → a reply reminder is pending
	focused   bool
	height    int
	width     int
}

func (cl *chatList) visibleChats() []ipc.Chat {
	if cl.query == "" {
		return cl.chats
	}
	q := strings.ToLower(cl.query)
	var result []ipc.Chat
	for _, c := range cl.chats {
		if strings.Contains(strings.ToLower(c.Name), q) {
			result = append(result, c)
		}
	}
	return result
}

// nameFor returns the display name for a chat JID, or the JID if not found.
func (cl *chatList) nameFor(jid string) string {
	for _, c := range cl.chats {
		if c.JID == jid {
			if c.Name != "" {
				return c.Name
			}
			break
		}
	}
	return jid
}

func (cl *chatList) selectedJID() string {
	v := cl.visibleChats()
	if len(v) == 0 || cl.cursor >= len(v) {
		return ""
	}
	return v[cl.cursor].JID
}

func (cl *chatList) moveDown() {
	if cl.cursor < len(cl.visibleChats())-1 {
		cl.cursor++
	}
}

func (cl *chatList) moveUp() {
	if cl.cursor > 0 {
		cl.cursor--
	}
}

func (cl *chatList) top() { cl.cursor = 0 }
func (cl *chatList) bottom() {
	if v := cl.visibleChats(); len(v) > 0 {
		cl.cursor = len(v) - 1
	}
}

// stripZWJ sanitizes a string for terminal display by removing Unicode
// combiners that most terminal emulators cannot render as combined glyphs.
//
// The problem: WhatsApp names and messages often contain:
//   - ZWJ sequences: e.g. 👨‍👩‍👧‍👦 is 👨+ZWJ+👩+ZWJ+👧+ZWJ+👦 (U+200D joins them).
//     Terminals that don't support ZWJ render each component separately,
//     producing unexpected widths and layout overflow.
//   - Skin-tone modifiers: e.g. 👍🏼 is 👍 + U+1F3FC. Terminals that don't
//     combine them display the modifier as a standalone box character (□).
//   - Variation selectors: change the presentation of the preceding glyph;
//     unsupported terminals may render them as extra chars.
//
// The fix: strip all these invisible combiners before display and before any
// width measurement with runewidth.StringWidth. The trade-off is that emoji
// lose their skin tone and family combinations, which is acceptable because
// the terminal can't display them correctly anyway.
//
// This is a package-level helper — use it in every ui file whenever text from
// WhatsApp (chat names, sender names, message content) is rendered or measured.
func stripZWJ(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x200D: // zero width joiner
		case r == 0xFE0E, r == 0xFE0F: // variation selectors
		case r >= 0x1F3FB && r <= 0x1F3FF: // skin-tone modifiers
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (cl chatList) view() string {
	if cl.width < 6 || cl.height < 4 {
		return ""
	}
	innerHeight := cl.height - 2
	// border(2) + styleChatItem padding(2) = 4
	nameWidth := cl.width - 4

	visible := cl.visibleChats()

	// Keep cursor vertically centered.
	start := cl.cursor - innerHeight/2
	if start < 0 {
		start = 0
	}
	end := start + innerHeight
	if end > len(visible) {
		end = len(visible)
		start = end - innerHeight
		if start < 0 {
			start = 0
		}
	}

	lines := make([]string, 0, innerHeight)
	if len(visible) == 0 && cl.query != "" {
		lines = append(lines, styleMuted.Render(" no results"))
	}
	for i := start; i < end; i++ {
		chat := visible[i]

		badge := ""
		badgeW := 0
		if cl.reminders[chat.JID] {
			badge = styleReminder.Render(" ⏰")
			badgeW = 3 // leading space + emoji (2 cols)
		} else if cl.unread[chat.JID] {
			badge = styleUnreadBadge.Render(" ●")
			badgeW = 2 // leading space + dot glyph
		}

		available := nameWidth - badgeW
		// Strip before truncation so the width budget is measured correctly.
		clean := stripZWJ(chat.Name)
		name := runewidth.Truncate(clean, available, "")
		pad := available - runewidth.StringWidth(name)
		if pad < 0 {
			pad = 0
		}
		line := name + strings.Repeat(" ", pad) + badge

		if i == cl.cursor {
			lines = append(lines, styleChatSelected.Render(line))
		} else {
			lines = append(lines, styleChatItem.Render(line))
		}
	}
	for len(lines) < innerHeight {
		lines = append(lines, "")
	}

	panel := stylePanel
	if cl.focused {
		panel = stylePanelFocused
	}
	return panel.Width(cl.width - 2).Height(cl.height - 2).Render(strings.Join(lines, "\n"))
}
