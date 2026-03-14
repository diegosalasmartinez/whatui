package ui

import (
	"fmt"
	"strings"

	"github.com/diegosalas/whatui/internal/whatsapp"
)

type chatList struct {
	chats   []whatsapp.Chat
	cursor  int
	focused bool
	height  int
	width   int
}

func (cl *chatList) selectedJID() string {
	if len(cl.chats) == 0 {
		return ""
	}
	return cl.chats[cl.cursor].JID
}

func (cl *chatList) moveDown() {
	if cl.cursor < len(cl.chats)-1 {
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
	if len(cl.chats) > 0 {
		cl.cursor = len(cl.chats) - 1
	}
}

func (cl chatList) view() string {
	// Minimum to be drawable
	if cl.width < 6 || cl.height < 4 {
		return ""
	}
	var sb strings.Builder
	innerHeight := cl.height - 2 // subtract border rows
	innerWidth := cl.width - 4   // subtract border + padding

	// Determine visible window
	start := 0
	if cl.cursor >= innerHeight {
		start = cl.cursor - innerHeight + 1
	}
	end := start + innerHeight
	if end > len(cl.chats) {
		end = len(cl.chats)
	}

	lines := make([]string, 0, innerHeight)
	for i := start; i < end; i++ {
		chat := cl.chats[i]
		name := chat.Name
		if len(name) > innerWidth-4 {
			name = name[:innerWidth-4]
		}
		badge := ""
		if chat.UnreadCount > 0 {
			badge = styleUnreadBadge.Render(fmt.Sprintf(" %d", chat.UnreadCount))
		}
		line := fmt.Sprintf("%-*s%s", innerWidth-4, name, badge)
		if i == cl.cursor {
			lines = append(lines, styleChatSelected.Render(line))
		} else {
			lines = append(lines, styleChatItem.Render(line))
		}
	}
	// Pad remaining lines
	for len(lines) < innerHeight {
		lines = append(lines, "")
	}
	sb.WriteString(strings.Join(lines, "\n"))

	panel := stylePanel
	if cl.focused {
		panel = stylePanelFocused
	}
	return panel.Width(cl.width - 2).Height(cl.height - 2).Render(sb.String())
}
