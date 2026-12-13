package cycle

import "time"

// WorkHours is how many working hours (Monday to Friday, counted by the hour from since) passed until now.
// Ported from work_hours_since (dotfiles task/cycle.sh).
func WorkHours(since, now time.Time) int {
	h := 0
	for t := since; t.Before(now); t = t.Add(time.Hour) {
		if wd := t.Weekday(); wd != time.Saturday && wd != time.Sunday {
			h++
		}
	}
	return h
}
