package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestHelpListsCommands(t *testing.T) {
	code, out, _ := run("help")
	if code != 0 || !strings.Contains(out, "version") || !strings.Contains(out, "step") {
		t.Fatalf("help: %d %q", code, out)
	}
}

// help comes in three blocks, each command in one (the agents' and the maintenance ones out of the user's).
func TestHelpGroups(t *testing.T) {
	_, out, _ := run("help")
	you, agents, upkeep := strings.Index(out, "\nYou:\n"), strings.Index(out, "\nAgents:\n"), strings.Index(out, "\nMaintenance:\n")
	if you < 0 || agents < you || upkeep < agents {
		t.Fatalf("blocks: %q", out)
	}
	for name, at := range map[string]int{"open": you, "ready": agents, "doctor": upkeep, "hook": agents, "park": you} {
		i := strings.Index(out, "\n  "+name+" ")
		next := len(out)
		for _, b := range []int{you, agents, upkeep} {
			if b > at && b < next {
				next = b
			}
		}
		if i < at || i > next {
			t.Errorf("%s not in its block", name)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, errw := run("nope"); code != 2 || !strings.Contains(errw, "unknown command") {
		t.Fatalf("unknown: %d %q", code, errw)
	}
}

func TestStep(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"step", "build", "check"}, "build → check: usual"},
		{[]string{"step", "dev", "pr"}, "build → ship: unusual"},
		{[]string{"step", "build", "ship", "--no-check"}, "build → ship: usual"},
	}
	for _, tt := range tests {
		code, out, errw := run(tt.args...)
		if code != 0 || !strings.Contains(out, tt.want) {
			t.Errorf("%v: %d %q %q", tt.args, code, out, errw)
		}
	}
}
