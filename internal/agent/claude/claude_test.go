package claude

import (
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/model"
)

func TestArgs(t *testing.T) {
	base := agent.Spec{Role: model.RoleReviewer, Label: "6424 · x", RolesDir: "/d/roles", Session: "u1"}
	cases := []struct {
		name string
		edit func(*agent.Spec)
		want string
	}{
		{"new", func(*agent.Spec) {}, "--append-system-prompt-file /d/roles/reviewer.md -n 6424 · x · reviewer --settings /d/roles/settings-200k.json --session-id u1"},
		{"resume, model, effort, 1M", func(s *agent.Spec) { s.Resume, s.Model, s.Effort, s.Window1M = true, "opus", "high", true },
			"--append-system-prompt-file /d/roles/reviewer.md -n 6424 · x · reviewer --model opus --effort high --settings /d/roles/settings-1m.json --resume u1"},
		{"the vault note's folder", func(s *agent.Spec) { s.Dirs = []string{"/v/tasks/6424-x"} },
			"--append-system-prompt-file /d/roles/reviewer.md -n 6424 · x · reviewer --settings /d/roles/settings-200k.json --add-dir /v/tasks/6424-x --session-id u1"},
	}
	for _, c := range cases {
		s := base
		c.edit(&s)
		if got := strings.Join(Runtime{}.Args(s), " "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
