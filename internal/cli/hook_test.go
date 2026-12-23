package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/agentstate"
)

func TestHookAgentState(t *testing.T) {
	state := t.TempDir()
	_, run := fixture(t, map[string]string{"BATON_STATE_DIR": state, "TMUX_PANE": "%7", "TMUX": "/tmp/tmux-1/b,9,0",
		"BATON_AGENT": "t1-implementer"})
	reg := agentstate.Registry{Dir: filepath.Join(state, "agents")}
	hook := func(event string) (int, string) {
		host.Stdin = strings.NewReader(event)
		code, _, errw := run("hook", "agent-state")
		return code, errw
	}
	if code, errw := hook(`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/t/t1"}`); code != 0 || errw != "" {
		t.Fatalf("prompt: %d %q", code, errw)
	}
	e, err := reg.Get("s1")
	if err != nil || e.Status != "working" || e.Pane != "%7" || e.Tmux != "/tmp/tmux-1/b,9" || e.Name != "t1-implementer" || e.Cwd != "/t/t1" {
		t.Fatalf("entry: %+v %v", e, err)
	}
	if code, _ := hook(`{"hook_event_name":"Notification","session_id":"s1","notification_type":"permission_prompt"}`); code != 0 {
		t.Fatal(code)
	}
	if e, _ := reg.Get("s1"); e.Status != "blocked" {
		t.Fatalf("permission: %+v", e)
	}
	// bad input never fails the agent's session
	if code, errw := hook(`not json`); code != 0 || !strings.Contains(errw, "agent-state") {
		t.Fatalf("bad input: %d %q", code, errw)
	}
	if code, _ := hook(`{"hook_event_name":"SessionEnd","session_id":"s1"}`); code != 0 {
		t.Fatal(code)
	}
	if _, err := reg.Get("s1"); err == nil {
		t.Fatal("SessionEnd kept the entry")
	}
	if code, _, errw := run("hook", "other"); code == 0 || !strings.Contains(errw, "usage") {
		t.Fatalf("usage: %d %q", code, errw)
	}
}

// The Stop hook asks for a turn only when the agent did nothing of what it asks in this stage and round.
func TestHookStopSkipsTheTurn(t *testing.T) {
	stop := func(t *testing.T, run func(...string) (int, string, string)) bool {
		t.Helper()
		host.Stdin = strings.NewReader(`{"cwd":"` + mustGetwd(t) + `"}`)
		code, out, errw := run("hook", "stop")
		if code != 0 || errw != "" {
			t.Fatalf("stop: %d %s", code, errw)
		}
		return strings.Contains(out, `"block"`)
	}
	ok := func(t *testing.T, run func(...string) (int, string, string), args ...string) {
		t.Helper()
		if code, _, errw := run(args...); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errw)
		}
	}
	next := func(t *testing.T, dir, line string) {
		t.Helper()
		rewrite(t, filepath.Join(dir, "TASK.md"), func(s string) string {
			return regexp.MustCompile(`(?m)^## Next step\n.*$`).ReplaceAllString(s, "## Next step\n"+line)
		})
	}
	t.Run("nothing done: once", func(t *testing.T) {
		_, run := fixture(t, nil)
		ok(t, run, "stage", "t1", "build")
		if first, second := stop(t, run), stop(t, run); !first || second {
			t.Error("want one reminder, then none")
		}
	})
	t.Run("Next step changed", func(t *testing.T) {
		dir, run := fixture(t, map[string]string{"ANSWER": "y"})
		ok(t, run, "stage", "t1", "build")
		next(t, dir, "Half of it is written.")
		if first, second := stop(t, run), stop(t, run); first || second {
			t.Error("reminded after the line changed")
		}
		// the next stage starts from that line: nothing changed in it yet
		ok(t, run, "stage", "t1", "ship")
		if !stop(t, run) {
			t.Error("the new stage has no reminder")
		}
	})
	t.Run("task ready waits for the user", func(t *testing.T) {
		_, run := fixture(t, nil)
		ok(t, run, "stage", "t1", "build")
		ok(t, run, "ready", "t1", "build", "--note", "plan: x", "--check", "yes: y")
		if first, second := stop(t, run), stop(t, run); first || second {
			t.Error("reminded after task ready")
		}
	})
	t.Run("task ready moved the stage", func(t *testing.T) {
		_, run := fixture(t, nil)
		ok(t, run, "stage", "t1", "build")
		ok(t, run, "ready", "t1", "build", "--note", "plan: x", "--check", "yes: y")
		ok(t, run, "approve", "t1")
		ok(t, run, "ready", "t1", "check", "--note", "done")
		if stop(t, run) {
			t.Error("the implementer that moved it is reminded")
		}
		if first, second := stop(t, run), stop(t, run); !first || second {
			t.Error("the check's own agent: want one reminder")
		}
	})
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	d, err := host.Getwd()
	must0(t, err)
	return d
}
