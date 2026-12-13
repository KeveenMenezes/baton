package cli

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// issue-new: the form on a terminal, then the issue's or the work item's task.
func TestIssueNew(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"BATON_SPACES": "work"})
	saved := ghRepoOf
	t.Cleanup(func() { ghRepoOf = saved })
	ghRepoOf = func(context.Context, string) string { return "me/api" }
	answers := []string{}
	life.TTY = func() bool { return true }
	life.Line = func(string, io.Writer) (string, bool) {
		if len(answers) == 0 {
			return "", false
		}
		a := answers[0]
		answers = answers[1:]
		return a, true
	}
	if code, _, _ := w.run("issue-new", "--bogus"); code == 0 {
		t.Error("bad flag accepted")
	}
	w.tr.Issues = map[string]tracker.Issue{"me/api#100": {Title: "Fix the login"}}
	answers = []string{"Fix the login", "it breaks"}
	if code, out, errw := w.run("issue-new", "--github", "--no-open"); code != 0 || !strings.Contains(out+errw, "issue created: me/api#100") {
		t.Fatalf("github: %d %s %s", code, out, errw)
	}
	if !strings.Contains(strings.Join(w.tr.Calls, "\n"), "new-issue me/api Fix the login") {
		t.Errorf("calls: %v", w.tr.Calls)
	}
	if ds, _ := filepath.Glob(filepath.Join(w.root, "*fix-the-login*", "TASK.md")); len(ds) != 1 {
		t.Errorf("no task of the issue: %v", ds)
	}
	answers = []string{"2", "Crash on save", "", "abc"}
	if code, _, errw := w.run("issue-new", "--azure", "--no-open"); code == 0 || !strings.Contains(errw, "not a work item id: abc") {
		t.Errorf("bad parent: %d %s", code, errw)
	}
	answers = []string{"2", "Crash on save", "", "", "api"}
	if code, out, errw := w.run("issue-new", "--azure", "--no-open"); code != 0 || !strings.Contains(out+errw, "work item created: AB#900 (Bug)") {
		t.Fatalf("azure: %d %s %s", code, out, errw)
	}
	if ds, _ := filepath.Glob(filepath.Join(w.root, "900-*", "TASK.md")); len(ds) != 1 {
		t.Errorf("no task of the work item: %v", ds)
	}

	// with fzf the type is picked there and the form reads only the fields (the bash order: fzf, then the lines)
	life.Pick = func(_ string, opts []string) (string, bool) { return opts[2], true }
	t.Cleanup(func() { life.Pick = nil })
	w.tr.Calls = nil
	answers = []string{"Clean up", "", "", "api"}
	if code, out, errw := w.run("issue-new", "--azure", "--no-open"); code != 0 || !strings.Contains(out+errw, "(Task)") {
		t.Fatalf("azure with fzf: %d %s %s", code, out, errw)
	}
}
