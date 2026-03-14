package ui

import "github.com/charmbracelet/lipgloss"

var (
	colorBorder   = lipgloss.Color("240")
	colorSelected = lipgloss.Color("212")
	colorMuted    = lipgloss.Color("243")
	colorUnread   = lipgloss.Color("212")
	colorFromMe   = lipgloss.Color("86")
	colorSender   = lipgloss.Color("75")

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder)

	stylePanelFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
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
)
