package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui/boardview"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func boardFixture(t *testing.T, env map[string]string) (string, func(args ...string) (int, string, string)) {
	t.Helper()
	bin, _ := filepath.Abs("../mux/herdr/testdata/herdr")
	vars := map[string]string{"HERDR_BIN_PATH": bin, "BATON_SPACES": "work", "TASK_PR_CACHE_ONLY": "1"}
	for k, v := range env {
		vars[k] = v
	}
	dir, run := fixture(t, vars)
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(activeMD), 0o644); err != nil {
		t.Fatal(err)
	}
	ep := filepath.Join(filepath.Dir(dir), "_epics", "env")
	if err := os.MkdirAll(ep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ep, "EPIC.md"), []byte("---\nshort: ENV\ntitle: Environment\n---\n# env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, run
}

func TestBoardOnceAndJSON(t *testing.T) {
	_, run := boardFixture(t, map[string]string{"BOARD_COLS": "100", "BOARD_LINES": "12"})
	code, out, errw := run("board", "env", "--once")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 12 || strings.Contains(out, "\x1b[K") {
		t.Errorf("%d lines: %q", len(lines), out)
	}
	for _, want := range []string{"ENV · Environment", "\x1b[38;2;255;192;102mwork", "WIP 1/3 · 1 tasks", "planned (1)", "t1",
		"impl:idle", "Write the code.", boardview.Footer} {
		if !strings.Contains(out, want) {
			t.Errorf("--once lacks %q:\n%s", want, out)
		}
	}
	code, js, _ := run("board", "--json")
	if code != 0 || !strings.Contains(js, "\"planned\": [\n    \"t1\"\n  ],") || !strings.Contains(js, `"done": []`) {
		t.Errorf("--json: %s", js)
	}
	if code, _, errw := run("board", "nope", "--once"); code == 0 || !strings.Contains(errw, "epic not found: nope") {
		t.Errorf("unknown epic: %d %s", code, errw)
	}
	if code, _, errw := run("board", "env"); code == 0 || !strings.Contains(errw, "board needs a terminal") {
		t.Errorf("no terminal: %d %s", code, errw)
	}
}

// The live board: the model the command builds loads the epic, acts through this binary (BATON_SELF) and traces.
func TestBoardLive(t *testing.T) {
	root := t.TempDir()
	trace := filepath.Join(root, "trace")
	calls := filepath.Join(root, "calls")
	bin := filepath.Join(root, "task-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" >>"+calls+"\necho done: \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, run := boardFixture(t, map[string]string{"BOARD_TRACE": trace, "BATON_SELF": bin, "XDG_CACHE_HOME": root, "TASK_AUTOPARK_EVERY": "86400",
		"BOARD_COLS": "100", "BOARD_LINES": "12"})
	var frame string
	host.Screen = func(m tea.Model) (tea.Model, error) {
		m = tuitest.Drive(m, m.Init())
		m = tuitest.Send(m, tuitest.Key("p"))
		frame = m.View().Content
		return m, nil
	}
	if code, _, errw := run("board", "env"); code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	b, _ := os.ReadFile(calls)
	if got := string(b); got != "autopark env\nact park t1\n" {
		t.Errorf("calls %q", got)
	}
	if !strings.Contains(frame, "done: act park t1") {
		t.Errorf("frame %q", frame)
	}
	tr, _ := os.ReadFile(trace)
	if !strings.HasPrefix(string(tr), "reload\nreload\n") || !strings.Contains(string(tr), "write") {
		t.Errorf("trace %q", tr)
	}
	// the board's run stamps its epic only: baton watch's all-epics stamp stays as it was, so the watch still parks
	// the other epics on its tick
	all, mine := filepath.Join(root, "task", "autopark.stamp"), filepath.Join(root, "task", "autopark-env.stamp")
	if _, err := os.Stat(all); err == nil {
		t.Error("the board's auto-park of one epic touched the all-epics stamp")
	}
	// a fresh stamp of its own (it ran this period): the board leaves it alone
	_ = os.Remove(calls)
	if code, _, _ := run("board", "env"); code != 0 {
		t.Fatal(code)
	}
	if b, _ := os.ReadFile(calls); string(b) != "act park t1\n" {
		t.Errorf("with a fresh epic stamp: calls %q", b)
	}
	// a fresh all-epics stamp (baton watch parked every epic): left alone too
	_ = os.Remove(calls)
	_ = os.Remove(mine)
	touch(all, time.Now())
	if code, _, _ := run("board", "env"); code != 0 {
		t.Fatal(code)
	}
	if b, _ := os.ReadFile(calls); string(b) != "act park t1\n" {
		t.Errorf("with a fresh watch stamp: calls %q", b)
	}
}
