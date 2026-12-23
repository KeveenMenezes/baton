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

// Another name of a command stays out of help and runs all the same.
func TestHelpHidesDuplicates(t *testing.T) {
	_, run := fixture(t, nil)
	_, out, _ := run("help")
	for _, n := range []string{"pick", "review-finding", "pr-body", "list"} {
		if strings.Contains(out, "\n  "+n+" ") {
			t.Errorf("help shows %s", n)
		}
		if !commands[n].Hidden {
			t.Errorf("%s is not a hidden command", n)
		}
	}
	if strings.Contains(epicUsage, "relayout") || strings.Contains(out, "ctrl+a T") {
		t.Errorf("help still has the old texts:\n%s", out)
	}
	for _, a := range [][]string{{"list"}, {"review-finding", "t1", "list"}, {"pr-body", "t1"}} {
		if code, _, errw := run(a...); code != 0 {
			t.Errorf("%v: %d %s", a, code, errw)
		}
	}
}

// The errors that come from the core name the command that was run.
func TestErrorsNameTheProgram(t *testing.T) {
	for _, p := range []string{"task", "baton"} {
		_, run := fixture(t, map[string]string{"BATON_PROG": p})
		if _, _, errw := run("accept", "t1", "pass", "a9"); !strings.Contains(errw, "("+p+" accept t1 list)") {
			t.Errorf("%s: %q", p, errw)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, errw := run("nope"); code != 2 || !strings.Contains(errw, "unknown command") {
		t.Fatalf("unknown: %d %q", code, errw)
	}
	_, run := fixture(t, map[string]string{"BATON_PROG": "task"}) // run as the task link, it says task
	if _, _, errw := run("nope"); !strings.HasPrefix(errw, "task: unknown command \"nope\" (task help)") {
		t.Errorf("as task: %q", errw)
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

// The bash task's names run their baton command (task is a link to baton); a retired one says why.
func TestLegacyNames(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{[]string{"ls", "--all"}, []string{"list", "--all"}},
		{[]string{"st", "t1"}, []string{"status", "t1"}},
		{[]string{"hooks", "--apply"}, []string{"doctor", "hooks", "--apply"}},
		{[]string{"compact-memory"}, []string{"doctor", "compact-memory"}},
		{[]string{"review", "o/r", "3"}, []string{"__review", "o/r", "3"}},
		{[]string{"__tracker-start", "t1"}, []string{"tracker", "start", "t1"}},
		{[]string{"__pick-preview", "task", "t1"}, []string{"hub", "--preview", "task", "t1"}},
		{[]string{"open", "ls"}, []string{"open", "ls"}},
	} {
		if got := resolveLegacy(tc.in); strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("%v: %v, want %v", tc.in, got, tc.want)
		}
	}
	for old, to := range legacy {
		if _, ok := commands[to[0]]; !ok {
			t.Errorf("%s: %s is not a command", old, to[0])
		}
		if _, clash := commands[old]; clash {
			t.Errorf("%s is a command and an old name", old)
		}
	}
	if code, _, errw := run("migrate"); code != 2 || !strings.Contains(errw, "retired") {
		t.Errorf("migrate: %d %q", code, errw)
	}
	for _, args := range [][]string{{"epic", "pick"}, {"board", "e1", "--restart"}} {
		if code, _, errw := run(args...); code == 0 || !strings.Contains(errw, "retired") {
			t.Errorf("%v: %d %q", args, code, errw)
		}
	}
}
