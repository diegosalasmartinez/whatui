package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type mode int

const (
	modeNormal mode = iota
	modeInsert
	modeSearch
	modeAI
	modeAssistant
	modeSchedule
)

func (m mode) String() string {
	switch m {
	case modeInsert:
		return "INSERT"
	case modeSearch:
		return "SEARCH"
	case modeAI:
		return "AI"
	case modeAssistant:
		return "ASSIST"
	case modeSchedule:
		return "SCHEDULE"
	default:
		return "NORMAL"
	}
}

type statusBar struct {
	width     int
	mode      mode
	connected bool
	query     string // active search query, shown only in modeSearch
	notice    string // transient message (e.g. media download status), shown outside search
	reminder  string // persistent "N waiting: names" indicator, empty when none pending
	presence  string // open chat's presence ("escribiendo…"/"en línea"/…), empty when unknown
}

func (s statusBar) view() string {
	var modeStyle lipgloss.Style
	switch s.mode {
	case modeInsert:
		modeStyle = styleModeInsert
	case modeSearch:
		modeStyle = styleModeSearch
	default:
		modeStyle = styleModeNormal
	}

	connStr := "● connected "
	if !s.connected {
		connStr = "○ disconnected "
	}

	left := modeStyle.Render(s.mode.String())

	right := styleStatusBar.Render(connStr)
	if s.reminder != "" {
		right = styleStatusBar.Render(styleReminder.Render("⏰ "+s.reminder)+"  ") + right
	}
	if s.presence != "" {
		right = styleStatusBar.Render(stylePresence.Render(s.presence)+"  ") + right
	}

	var searchStr string
	if s.mode == modeSearch {
		searchStr = " / " + s.query + "▌"
	} else if s.notice != "" {
		searchStr = " " + s.notice
	}
	gap := s.width - lipgloss.Width(left) - lipgloss.Width(right) - lipgloss.Width(searchStr)
	if gap < 0 {
		gap = 0
	}
	middle := styleStatusBar.Render(searchStr + strings.Repeat(" ", gap))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, middle, right)
}
