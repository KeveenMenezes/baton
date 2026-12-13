package memory

import "testing"

func TestSetBlock(t *testing.T) {
	tests := []struct {
		name, text string
		lines      []string
		want       string
	}{
		{"replaces", "a\n<!-- repos:start -->\n- old\n<!-- repos:end -->\nb\n", []string{"- `x` — y"},
			"a\n<!-- repos:start -->\n- `x` — y\n<!-- repos:end -->\nb\n"},
		{"empties", "<!-- repos:start -->\n- old\n<!-- repos:end -->\n", nil, "<!-- repos:start -->\n<!-- repos:end -->\n"},
		{"no block", "a\nb\n", []string{"x"}, "a\nb\n"},
		{"no end drops the rest", "<!-- repos:start -->\nold\n", []string{"x"}, "<!-- repos:start -->\nx\n"},
	}
	for _, tt := range tests {
		if got := SetBlock(tt.text, ReposStart, ReposEnd, tt.lines); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
