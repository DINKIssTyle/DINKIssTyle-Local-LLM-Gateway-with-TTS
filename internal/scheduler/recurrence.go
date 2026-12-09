/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package scheduler

import (
	"fmt"
	"strings"
	"time"
)

// ResolveLocation resolves an IANA timezone string or falls back to time.Local.
func ResolveLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" || strings.EqualFold(tz, "local") {
		return time.Local
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Local
	}
	return loc
}

// ParseRunAt parses RFC3339 or common local date-time formats into time.Time.
func ParseRunAt(raw string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.Local
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("%w: run_at is empty", ErrInvalid)
	}
	// Try RFC3339 / RFC3339Nano first (preserves explicit offset).
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.In(loc), nil
		}
	}
	// Try local date-time layouts.
	localLayouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006/01/02 15:04:05",
		"2006/01/02 15:04",
	}
	for _, layout := range localLayouts {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%w: unsupported run_at format %q (use RFC3339 or YYYY-MM-DD HH:MM)", ErrInvalid, s)
}

// ValidateDateString validates an optional YYYY-MM-DD date string.
func ValidateDateString(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", fmt.Errorf("%w: invalid date %q (expected YYYY-MM-DD)", ErrInvalid, s)
	}
	return s, nil
}

func dateBounds(startDate, endDate string, loc *time.Location) (start time.Time, hasStart bool, end time.Time, hasEnd bool) {
	if loc == nil {
		loc = time.Local
	}
	if s := strings.TrimSpace(startDate); s != "" {
		if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
			start = t
			hasStart = true
		}
	}
	if e := strings.TrimSpace(endDate); e != "" {
		if t, err := time.ParseInLocation("2006-01-02", e, loc); err == nil {
			// End date is inclusive through 23:59:59.999999999.
			end = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
			hasEnd = true
		}
	}
	return
}

func daysInMonth(year int, month time.Month, loc *time.Location) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
}

// ComputeInitialNextRun calculates the first scheduled occurrence for a newly created/updated timer.
func ComputeInitialNextRun(t Timer, now time.Time) (time.Time, bool) {
	loc := ResolveLocation(t.Timezone)
	now = now.In(loc)
	anchor, err := ParseRunAt(t.RunAt, loc)
	if err != nil {
		return time.Time{}, false
	}
	startBound, hasStart, endBound, hasEnd := dateBounds(t.StartDate, t.EndDate, loc)

	if t.RepeatType == "" || t.RepeatType == RepeatNone {
		if hasStart && anchor.Before(startBound) {
			return time.Time{}, false
		}
		if hasEnd && anchor.After(endBound) {
			return time.Time{}, false
		}
		return anchor, true
	}

	// For recurring timers, start from the later of (anchor, startBound) and find
	// the first occurrence >= now (or if anchor itself is already in the future and valid, use it).
	earliest := now.Add(-time.Second)
	if hasStart && startBound.After(earliest) {
		earliest = startBound.Add(-time.Nanosecond)
	}
	// If anchor is on/after earliest and matches weekday constraint (for weekly), return anchor.
	if !anchor.Before(earliest) {
		if t.RepeatType != RepeatWeekly || matchesWeekday(anchor.Weekday(), t.RepeatWeekdays, anchor.Weekday()) {
			if hasEnd && anchor.After(endBound) {
				return time.Time{}, false
			}
			return anchor, true
		}
	}
	return ComputeNextRun(t, earliest)
}

func matchesWeekday(day time.Weekday, weekdays []int, fallback time.Weekday) bool {
	if len(weekdays) == 0 {
		return day == fallback
	}
	for _, w := range weekdays {
		if int(day) == w {
			return true
		}
	}
	return false
}

// ComputeNextRun returns the next occurrence strictly after `after`.
// Returns (zero, false) if the timer does not repeat or has passed its end_date.
func ComputeNextRun(t Timer, after time.Time) (time.Time, bool) {
	if t.RepeatType == "" || t.RepeatType == RepeatNone {
		return time.Time{}, false
	}
	loc := ResolveLocation(t.Timezone)
	after = after.In(loc)
	anchor, err := ParseRunAt(t.RunAt, loc)
	if err != nil {
		return time.Time{}, false
	}
	startBound, hasStart, endBound, hasEnd := dateBounds(t.StartDate, t.EndDate, loc)
	if hasStart && after.Before(startBound.Add(-time.Nanosecond)) {
		after = startBound.Add(-time.Nanosecond)
	}

	interval := t.RepeatInterval
	if interval < 1 {
		interval = 1
	}

	var candidate time.Time
	switch t.RepeatType {
	case RepeatInterval:
		step := time.Duration(interval) * time.Minute
		if anchor.After(after) {
			candidate = anchor
		} else {
			diff := after.Sub(anchor)
			steps := diff/step + 1
			candidate = anchor.Add(steps * step)
		}

	case RepeatDaily:
		hour, min, sec := anchor.Clock()
		baseDate := time.Date(after.Year(), after.Month(), after.Day(), hour, min, sec, 0, loc)
		if !baseDate.After(after) {
			baseDate = baseDate.AddDate(0, 0, 1)
		}
		if interval > 1 {
			anchorDay := time.Date(anchor.Year(), anchor.Month(), anchor.Day(), 0, 0, 0, 0, loc)
			candDay := time.Date(baseDate.Year(), baseDate.Month(), baseDate.Day(), 0, 0, 0, 0, loc)
			daysDiff := int(candDay.Sub(anchorDay).Hours() / 24)
			if daysDiff < 0 {
				baseDate = anchor
			} else if rem := daysDiff % interval; rem != 0 {
				baseDate = baseDate.AddDate(0, 0, interval-rem)
			}
		}
		candidate = baseDate

	case RepeatWeekly:
		hour, min, sec := anchor.Clock()
		days := normalizeWeekdays(t.RepeatWeekdays)
		if len(days) == 0 {
			days = []int{int(anchor.Weekday())}
		}
		base := time.Date(after.Year(), after.Month(), after.Day(), hour, min, sec, 0, loc)
		found := false
		// Search up to 14 days (or interval*7+7) ahead.
		limit := 14
		if interval > 1 {
			limit = interval*7 + 14
		}
		for offset := 0; offset <= limit; offset++ {
			cand := base.AddDate(0, 0, offset)
			if !cand.After(after) {
				continue
			}
			if !matchesWeekday(cand.Weekday(), days, anchor.Weekday()) {
				continue
			}
			if interval > 1 {
				anchorWeekStart := time.Date(anchor.Year(), anchor.Month(), anchor.Day()-int(anchor.Weekday()), 0, 0, 0, 0, loc)
				candWeekStart := time.Date(cand.Year(), cand.Month(), cand.Day()-int(cand.Weekday()), 0, 0, 0, 0, loc)
				weeksDiff := int(candWeekStart.Sub(anchorWeekStart).Hours() / (24 * 7))
				if weeksDiff >= 0 && weeksDiff%interval != 0 {
					continue
				}
			}
			candidate = cand
			found = true
			break
		}
		if !found {
			return time.Time{}, false
		}

	case RepeatMonthly:
		hour, min, sec := anchor.Clock()
		targetDay := anchor.Day()
		year, month := after.Year(), after.Month()
		for i := 0; i < 48; i++ {
			dim := daysInMonth(year, month, loc)
			day := targetDay
			if day > dim {
				day = dim
			}
			cand := time.Date(year, month, day, hour, min, sec, 0, loc)
			if cand.After(after) {
				if interval > 1 {
					monthsDiff := (year-anchor.Year())*12 + int(month-anchor.Month())
					if monthsDiff >= 0 && monthsDiff%interval != 0 {
						month++
						if month > time.December {
							month = time.January
							year++
						}
						continue
					}
				}
				candidate = cand
				break
			}
			month++
			if month > time.December {
				month = time.January
				year++
			}
		}
		if candidate.IsZero() {
			return time.Time{}, false
		}

	default:
		return time.Time{}, false
	}

	if hasEnd && candidate.After(endBound) {
		return time.Time{}, false
	}
	return candidate, true
}
