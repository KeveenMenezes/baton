package memory

import "testing"

// Ported from epic_digest's cases (dotfiles task/hooks/session-start.sh): the outputs below are what the awk prints.
func TestEpicDigest(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"full", "---\nstage: x\n---\n# Env\n\n## Goal\n\nOne line\nsecond line\n\nnot this\n\n## Tasks\n- a\n\n## Shared decisions\n- d1\n\n- d2\n\n## Log\n- l\n",
			"# Env\n\nGoal: One line\nsecond line\n\n## Shared decisions\n- d1\n\n- d2"},
		{"no goal", "# E\n## Shared decisions\n- d\n", "# E\n\n## Shared decisions\n- d"},
		{"goal only", "# E\n## Goal\ng\n", "# E\n\nGoal: g"},
		{"second title kept in a section", "# E\n## Shared decisions\n# not a title\n### sub\n", "# E\n\n## Shared decisions\n# not a title\n### sub"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		if got := EpicDigest(c.in); got != c.want {
			t.Errorf("%s: EpicDigest = %q, want %q", c.name, got, c.want)
		}
	}
}
