package watch

import (
	"context"
	"strings"
	"testing"
)

// A wait is told once while it lasts, and again when it comes back; a notice with no key is always told.
func TestSettleNotifiesOnce(t *testing.T) {
	w, m, s, _, _ := setup(t)
	count := func() int { return strings.Count(strings.Join(m.Calls, "\n"), "notify ") }
	wait := []Notice{{Key: "tester t1", Title: "t1 tester waits: tunnel down", Body: "x"}}
	for _, c := range []struct {
		notices []Notice
		want    int
	}{{wait, 1}, {wait, 1}, {nil, 1}, {wait, 2}, {[]Notice{{Title: "t1 done"}}, 3}, {[]Notice{{Title: "t1 done"}}, 4}} {
		s.notices = c.notices
		w.Tick(context.Background())
		if count() != c.want {
			t.Fatalf("%v: %d notifications, want %d\n%s", c.notices, count(), c.want, strings.Join(m.Calls, "\n"))
		}
	}
}
