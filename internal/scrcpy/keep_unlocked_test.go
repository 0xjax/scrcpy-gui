package scrcpy

import (
	"testing"
	"time"
)

func TestComputeKeepUnlockedRemainingMinutes(t *testing.T) {
	now := time.Date(2026, 12, 15, 8, 30, 0, 0, time.Local)
	cases := []struct {
		name  string
		until time.Time
		want  int
	}{
		{"zero", time.Time{}, 0},
		{"expired", now.Add(-1 * time.Second), 0},
		{"exact_now", now, 0},
		{"10_seconds", now.Add(10 * time.Second), 1},
		{"1_minute", now.Add(60 * time.Second), 1},
		{"14m01s", now.Add(14*time.Minute + 1*time.Second), 15},
		{"30_minutes", now.Add(30 * time.Minute), 30},
	}
	for _, tc := range cases {
		if got := ComputeKeepUnlockedRemainingMinutes(tc.until, now); got != tc.want {
			t.Fatalf("%s: ComputeKeepUnlockedRemainingMinutes = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestFormatKeepUnlockedRemaining(t *testing.T) {
	cases := []struct {
		mins int
		want string
	}{
		{-5, "1分"},
		{0, "1分"},
		{1, "1分"},
		{59, "59分"},
		{60, "1h"},
		{90, "1h30m"},
		{180, "3h"},
		{185, "3h05m"},
		{360, "6h"},
	}
	for _, tc := range cases {
		if got := FormatKeepUnlockedRemaining(tc.mins); got != tc.want {
			t.Fatalf("FormatKeepUnlockedRemaining(%d) = %q, want %q", tc.mins, got, tc.want)
		}
	}
}
