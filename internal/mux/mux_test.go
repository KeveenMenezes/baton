package mux

import "testing"

func TestCommand(t *testing.T) {
	cases := []struct {
		s    Start
		want string
	}{
		{Start{Kind: "claude", Args: []string{"--session-id", "abc-1"}}, "claude --session-id abc-1"},
		{Start{Name: "t1-impl", Kind: "claude", Dir: "/t/my task", Args: []string{"-n", "t1 · implementer", "--x", "it's"}},
			`cd '/t/my task' && BATON_AGENT=t1-impl claude -n 't1 · implementer' --x 'it'\''s'`},
		{Start{Kind: "claude", Args: []string{"", "$HOME", "a;b"}}, `claude '' '$HOME' 'a;b'`},
	}
	for _, c := range cases {
		if got := Command(c.s); got != c.want {
			t.Errorf("Command(%+v)\n got %s\nwant %s", c.s, got, c.want)
		}
	}
}
