package watch

import (
	"context"
	"errors"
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

// A notice the multiplexer could not show is told on the next tick.
func TestSettleNotifiesAgainAfterAFailure(t *testing.T) {
	w, m, s, _, _ := setup(t)
	s.notices = []Notice{{Key: "tester t1", Title: "t1 tester waits: tunnel down", Body: "x"}}
	m.Fail = map[string]error{"Notify": errors.New("connection refused")}
	w.Tick(context.Background())
	m.Fail = nil
	w.Tick(context.Background())
	w.Tick(context.Background())
	if n := strings.Count(strings.Join(m.Calls, "\n"), "notify "); n != 1 {
		t.Errorf("%d notifications, want 1", n)
	}
}
