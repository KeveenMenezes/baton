package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func TestCycleOnceAndHistory(t *testing.T) {
	_, run := fixture(t, map[string]string{"BOARD_COLS": "80", "BOARD_LINES": "30", "TASK_WORK_NAME": "acme"})
	if code, _, errw := run("stage", "t1", "build"); code != 0 {
		t.Fatal(errw)
	}
	code, out, errw := run("cycle", "t1")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	for _, want := range []string{"t1", "acme", "▶ build", "in build since", "next step"} {
		if !strings.Contains(out, want) {
			t.Errorf("frame lacks %q:\n%s", want, out)
		}
	}
	code, out, _ = run("cycle", "t1", "--history")
	if code != 0 || !strings.Contains(out, "· → build") || !strings.Contains(out, "rounds: 0") {
		t.Errorf("history %d: %s", code, out)
	}
	code, out, _ = run("cycle", ".", "--history", "--json")
	if code != 0 || !strings.HasPrefix(out, `{"changes": [{"at": "2026-12-13T09:`) || !strings.Contains(out, `"stage": "build", "by": "`) {
		t.Errorf("history json %d: %s", code, out)
	}
	for _, bad := range [][]string{{"cycle", "t1", "--json"}, {"cycle", "t1", "--watch", "--history"}, {"cycle", "t1", "--nope"}} {
		if code, _, _ := run(bad...); code == 0 {
			t.Errorf("%v: accepted", bad)
		}
	}
	if code, _, errw := run("cycle", "t1", "--watch"); code == 0 || !strings.Contains(errw, "needs a terminal") {
		t.Errorf("no terminal: %d %s", code, errw)
	}
}

// The live panel: keys act through this binary (BATON_SELF) as the user; the message shows the answer; PANEL_TRACE gets the writes.
func TestCycleWatch(t *testing.T) {
	root := t.TempDir()
	calls, trace := filepath.Join(root, "calls"), filepath.Join(root, "trace")
	bin := filepath.Join(root, "task-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$TASK_STAGE_BY $*\" >>"+calls+"\necho ok: \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, run := fixture(t, map[string]string{"BATON_SELF": bin, "PANEL_TRACE": trace, "BOARD_COLS": "80", "BOARD_LINES": "30"})
	if code, _, errw := run("stage", "t1", "build"); code != 0 {
		t.Fatal(errw)
	}
	clockAt(t)
	var view string
	host.Screen = func(m tea.Model) (tea.Model, error) {
		m = tuitest.Drive(m, m.Init())
		m = tuitest.Send(m, tuitest.Key("s"))
		m = tuitest.Send(m, tuitest.Key("c"))
		view = m.View().Content
		return m, nil
	}
	if code, _, errw := run("cycle", "t1", "--watch"); code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	if b, _ := os.ReadFile(calls); string(b) != "user act stage t1 check\n" {
		t.Errorf("calls %q", b)
	}
	if !strings.Contains(view, "ok: act stage t1 check") {
		t.Errorf("view %q", view)
	}
	if b, _ := os.ReadFile(trace); !strings.HasPrefix(string(b), "write\n") {
		t.Errorf("trace %q", b)
	}
}
