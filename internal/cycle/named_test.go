package cycle

import "testing"

func TestNamed(t *testing.T) {
	for _, c := range []struct{ in, prog, want string }{
		{"then task ready . check", "", "then baton ready . check"},
		{"then task ready . check", "task", "then task ready . check"},
		{"(details: task accept . list, task finding . list)", "b", "(details: b accept . list, b finding . list)"},
		{"the task cycle; written by task; this task is open", "", "the task cycle; written by task; this task is open"},
	} {
		if got := Named(c.in, c.prog); got != c.want {
			t.Errorf("Named(%q, %q) = %q, want %q", c.in, c.prog, got, c.want)
		}
	}
}
