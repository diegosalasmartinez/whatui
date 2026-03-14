package ui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

type mode int

const (
	modeNormal mode = iota
	modeInsert
)

func (m mode) String() string {
	switch m {
	case modeInsert:
		return "INSERT"
	default:
		return "NORMAL"
	}
}

type statusBar struct {
	width     int
	mode      mode
	connected bool
}

func (s statusBar) view() string {
	var modeStyle lipgloss.Style
	if s.mode == modeInsert {
		modeStyle = styleModeInsert
	} else {
		modeStyle = styleModeNormal
	}

	connStr := "● connected "
	if !s.connected {
		connStr = "○ disconnected "
	}

	left := modeStyle.Render(s.mode.String())
	right := styleStatusBar.Render(connStr)
	gap := s.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 0 {
		gap = 0
	}
	middle := styleStatusBar.Render(fmt.Sprintf("%*s", gap, ""))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, middle, right)
}
