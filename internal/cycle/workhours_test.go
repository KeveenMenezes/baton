package cycle

import (
	"testing"
	"time"
)

func TestWorkHours(t *testing.T) {
	fri := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) // a Friday
	for _, c := range []struct {
		name  string
		since time.Time
		now   time.Time
		want  int
	}{
		{"same day", fri, fri.Add(5 * time.Hour), 5},
		{"over the weekend", fri, fri.Add(72 * time.Hour), 12 + 12},
		{"in the future", fri, fri.Add(-time.Hour), 0},
		{"a whole week", fri, fri.Add(7 * 24 * time.Hour), 5 * 24},
	} {
		if got := WorkHours(c.since, c.now); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
