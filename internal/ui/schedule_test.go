package ui

import (
	"testing"
	"time"
)

func TestParseScheduleTime(t *testing.T) {
	// A fixed reference: Tuesday 2026-07-28 14:30 local.
	now := time.Date(2026, 7, 28, 14, 30, 0, 0, time.Local)

	tests := []struct {
		in   string
		want time.Time
	}{
		{"30m", now.Add(30 * time.Minute)},
		{"2h", now.Add(2 * time.Hour)},
		{"1h30m", now.Add(90 * time.Minute)},
		{"2d", now.AddDate(0, 0, 2)},
		{"18:00", time.Date(2026, 7, 28, 18, 0, 0, 0, time.Local)},
		{"09:00", time.Date(2026, 7, 29, 9, 0, 0, 0, time.Local)}, // already past today → tomorrow
		{"tomorrow", time.Date(2026, 7, 29, 9, 0, 0, 0, time.Local)},
		{"tomorrow 8:15", time.Date(2026, 7, 29, 8, 15, 0, 0, time.Local)},
		{"  2H ", now.Add(2 * time.Hour)}, // trimmed and case-insensitive
		// Natural phrasing.
		{"in 1min", now.Add(time.Minute)},
		{"in 5 minutes", now.Add(5 * time.Minute)},
		{"1 hour 30 minutes", now.Add(90 * time.Minute)},
		{"in 2 hours", now.Add(2 * time.Hour)},
		{"45s", now.Add(45 * time.Second)},
		{"3 days", now.AddDate(0, 0, 3)},
	}

	for _, tt := range tests {
		got, err := parseScheduleTime(tt.in, now)
		if err != nil {
			t.Errorf("parseScheduleTime(%q): unexpected error %v", tt.in, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("parseScheduleTime(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestParseScheduleTimeErrors(t *testing.T) {
	now := time.Date(2026, 7, 28, 14, 30, 0, 0, time.Local)
	for _, in := range []string{"", "soon", "25:00", "18:99", "0m", "-1h"} {
		if _, err := parseScheduleTime(in, now); err == nil {
			t.Errorf("parseScheduleTime(%q): expected error, got nil", in)
		}
	}
}
