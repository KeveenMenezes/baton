package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/tracker"
	"github.com/KeveenMenezes/baton/internal/tracker/fake"
)

// withTracker swaps the adapters for one fake for the test.
func withTracker(t *testing.T, f *fake.Tracker) {
	t.Helper()
	saved := trackers
	t.Cleanup(func() { trackers = saved })
	trackers = func(*env) (tracker.Tracker, tracker.Tracker, tracker.PRs) { return f, f, f }
}

func ticketed(t *testing.T, dir, ticket string) {
	t.Helper()
	md := "---\nticket: " + ticket + "\nstatus: active\n---\n" + taskMD
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readMD(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Ported from the e2e checks of __tracker-start (dotfiles task/tests/e2e.sh).
func TestTrackerStart(t *testing.T) {
	me := "bob,me"
	for _, c := range []struct {
		name, ticket, spaces string
		code                 int
		log, field           string
	}{
		{"github", "me/tool#5", "", 0, "tracker: me/tool#5 assigned to me, branch feat/5/x linked", "upstream_assignees: bob,me"},
		{"github, read fails", "me/tool#6", "", 1, "tracker: could not read me/tool#6", ""},
		{"azure in work", "120", "work", 0, "tracker: AB#120 assigned to me, state Active", ""},
		{"azure fails", "121", "work", 1, "tracker: could not update AB#121 (see ~/.local/state/task/tracker.log)", ""},
		{"work item outside work", "120", "personal", 0, "", ""},
		{"no ticket", "", "work", 0, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, run := fixture(t, map[string]string{"BATON_SPACES": c.spaces})
			ticketed(t, dir, c.ticket)
			f := &fake.Tracker{Starts: map[string]tracker.Started{
				"me/tool#5": {Done: []string{"assigned to me", "branch feat/5/x linked"}, Assignees: &me},
				"120":       {Done: []string{"assigned to me"}, State: "Active"},
			}}
			withTracker(t, f)
			code, _, errw := run("tracker", "start", "t1")
			if code != c.code {
				t.Fatalf("code %d: %s", code, errw)
			}
			md := readMD(t, dir)
			if c.log == "" && strings.Contains(md, "tracker:") || c.log != "" && !strings.Contains(md, c.log) {
				t.Errorf("log: want %q in\n%s", c.log, md)
			}
			if c.field != "" && !strings.Contains(md, "\n"+c.field+"\n---\n") {
				t.Errorf("front matter: want %q in\n%s", c.field, md)
			}
			if !strings.Contains(errw, " t1 "+c.ticket) {
				t.Errorf("stderr: %q", errw)
			}
		})
	}
}

func TestTrackerPRAndItem(t *testing.T) {
	_, run := fixture(t, nil)
	f := &fake.Tracker{Lines: map[string]string{"/w/a": "a #1 open"},
		Items: map[string]tracker.Item{"me/tool#5": {Ref: "me/tool#5", Title: "Fix", State: "open"}}}
	withTracker(t, f)
	if _, out, _ := run("tracker", "pr", "/w/a", "/w/b"); out != "a #1 open\n" {
		t.Errorf("pr: %q", out)
	}
	if _, out, _ := run("tracker", "item", "me/tool#5"); out != `{"ref":"me/tool#5","title":"Fix","state":"open","url":""}`+"\n" {
		t.Errorf("item: %q", out)
	}
	if code, _, errw := run("tracker", "item", "me/tool#9"); code != 1 || !strings.Contains(errw, "not found: me/tool#9") {
		t.Errorf("item missing: %d %q", code, errw)
	}
	if code, _, errw := run("tracker", "nope"); code == 0 || !strings.Contains(errw, "usage: task tracker start") {
		t.Errorf("usage: %d %q", code, errw)
	}
}

// status --pr: the PR lines of each worktree, in the JSON (no wts) and after each task's lines in the text.
func TestStatusPR(t *testing.T) {
	dir, run := statusFixture(t, "testdata/no-herdr")
	f := &fake.Tracker{Lines: map[string]string{filepath.Join(dir, "api"): "api #7 open ✓ checks approved"}}
	withTracker(t, f)
	code, out, errw := run("status", "--pr", "--json")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	if !strings.Contains(out, "\"prs\": [\n      \"api #7 open ✓ checks approved\"\n    ]") || strings.Contains(out, `"wts"`) {
		t.Errorf("json:\n%s", out)
	}
	_, txt, _ := run("status", "--pr")
	if !strings.HasSuffix(txt, "     pr: api #7 open ✓ checks approved\n") {
		t.Errorf("text:\n%s", txt)
	}
	f.Lines = nil
	_, txt, _ = run("status", "--pr")
	if strings.Contains(txt, "pr:") {
		t.Errorf("no PR still printed:\n%s", txt)
	}
}
