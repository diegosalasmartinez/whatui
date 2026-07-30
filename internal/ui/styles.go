package ui

import "github.com/charmbracelet/lipgloss"

// senderPalette is a set of visually distinct terminal colors for group chat
// participants. Each sender is hashed to a stable index into this slice.
var senderPalette = []lipgloss.Color{
	"75",  // blue
	"213", // pink
	"208", // orange
	"118", // lime
	"141", // purple
	"81",  // cyan
	"203", // red-orange
	"178", // gold
	"156", // light green
	"183", // lavender
}

func styleForSender(sender string) lipgloss.Style {
	var h int
	for _, b := range []byte(sender) {
		h = h*31 + int(b)
	}
	if h < 0 {
		h = -h
	}
	color := senderPalette[h%len(senderPalette)]
	return lipgloss.NewStyle().Foreground(color).Bold(true)
}

var (
	colorBorder   = lipgloss.Color("240")
	colorSelected = lipgloss.Color("212")
	colorMuted    = lipgloss.Color("243")
	colorUnread   = lipgloss.Color("212")
	colorFromMe   = lipgloss.Color("86")
	colorSender   = lipgloss.Color("75")

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(colorBorder)

	stylePanelFocused = lipgloss.NewStyle().
				Border(lipgloss.NormalBorder()).
				BorderForeground(colorSelected)

	styleChatItem = lipgloss.NewStyle().Padding(0, 1)

	styleChatSelected = lipgloss.NewStyle().
				Padding(0, 1).
				Bold(true).
				Foreground(colorSelected)

	styleUnreadBadge = lipgloss.NewStyle().
				Foreground(colorUnread).
				Bold(true)

	styleMuted = lipgloss.NewStyle().Foreground(colorMuted)

	// styleReminder marks contacts waiting on a reply, in the chat list and the
	// status bar.
	styleReminder = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)

	// styleReceiptRead colors the double-check blue once a message is read;
	// sent/delivered ticks use the muted style.
	styleReceiptRead = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)

	// stylePresence renders the open chat's typing/online indicator.
	stylePresence = lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Italic(true)

	// styleSelectedMsg highlights the header row of the selected message as a
	// full-width bar, so selection is visible without shifting any text.
	styleSelectedMsg = lipgloss.NewStyle().
				Background(lipgloss.Color("238")).
				Foreground(lipgloss.Color("255")).
				Bold(true)

	styleFromMe = lipgloss.NewStyle().Foreground(colorFromMe)

	styleSender = lipgloss.NewStyle().Foreground(colorSender).Bold(true)

	styleStatusBar = lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("235"))

	styleModeNormal = lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("63")).
			Foreground(lipgloss.Color("255")).
			Bold(true)

	styleModeInsert = lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("green")).
			Foreground(lipgloss.Color("255")).
			Bold(true)

	styleModeSearch = lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("214")).
			Foreground(lipgloss.Color("0")).
			Bold(true)
)
