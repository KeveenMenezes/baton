package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/hub"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

// hubVectors presses every letter and enter on a row, answers what it asks (each option of a picker), and returns
// the argument vectors the hub ran or became.
func hubVectors(t *testing.T, row hub.Row, epics []hub.Epic) [][]string {
	t.Helper()
	keys := []string{"enter"}
	for c := 'a'; c <= 'z'; c++ {
		keys = append(keys, string(c), strings.ToUpper(string(c)))
	}
	var got [][]string
	for _, k := range keys {
		for option := 0; option < 10; option++ {
			f := &recorder{Fake: tui.Fake{
				Out: map[string]string{"autopark --dry-run": "would park t1\n", "close " + row.Key: "baton: cancelled (no terminal?)\n"},
				Err: map[string]error{"close " + row.Key: errors.New("exit status 1")}}}
			m := &hub.Model{Act: f, Cols: 120, Lines: 30, Fixed: true,
				Load: func(context.Context, bool, bool, hub.PRs) ([]hub.Row, []hub.Epic) {
					return []hub.Row{row}, epics
				},
				Preview: func(context.Context, string, string, int, int) string { return "" },
			}
			tuitest.Drive(m, m.Init())
			tuitest.Send(m, tuitest.Key(k))
			picker := false
			for i := 0; i < 5 && m.Ask() != ""; i++ {
				switch q := m.Ask(); {
				case strings.HasSuffix(q, "?"):
					tuitest.Send(m, tuitest.Key("y"))
				case strings.HasSuffix(q, "› "):
					picker = true
					for range option {
						tuitest.Send(m, tuitest.Key("down"))
					}
					tuitest.Send(m, tuitest.Key("enter"))
				default:
					for _, d := range []string{"1", "2", "3", "enter"} {
						tuitest.Send(m, tuitest.Key(d))
					}
				}
			}
			got = append(got, f.vectors...)
			if m.Become != nil {
				got = append(got, m.Become)
			}
			if !picker {
				break
			}
		}
	}
	return got
}

// recorder keeps the argument vectors as they are (Fake joins them).
type recorder struct {
	tui.Fake
	vectors [][]string
}

func (r *recorder) Run(ctx context.Context, args ...string) (string, error) {
	r.vectors = append(r.vectors, args)
	return r.Fake.Run(ctx, args...)
}

// Every hub key runs a command the CLI accepts: each argument vector goes through the real parser. A command may
// still refuse for the state of the task; it may not be unknown, nor take an unknown option, nor print its usage.
func TestHubKeysReachTheCLI(t *testing.T) {
	folder := t.TempDir()
	const e1 = "261213-first"
	epics := []hub.Epic{{ID: e1, Label: "first"}, {ID: "261213-second", Label: "second"}}
	var all [][]string
	for _, r := range []hub.Row{{Kind: "task", Key: "t1"}, {Kind: "epic", Key: e1}, {Kind: "dir", Key: folder}, {Kind: "new", Key: "-"}} {
		all = append(all, hubVectors(t, r, epics)...)
	}
	slices.SortFunc(all, slices.Compare)
	all = slices.CompactFunc(all, slices.Equal)
	var names []string
	for _, v := range all {
		names = append(names, strings.Join(v, " "))
	}
	for _, want := range []string{"act advance t1", "act stage t1 check", "act stage t1 ship", "act ask t1", "act undo t1", "cycle t1 --history",
		"act park t1", "close t1", "close t1 --yes", "open t1", "open " + folder, "new-wizard", "epic new", "epic open " + e1,
		"epic sync " + e1, "epic close " + e1, "agent t1 reviewer --focus", "agent " + e1 + " controller --focus",
		"move t1 " + e1, "relink t1 123 --rename", "relink t1 123 --rename --yes", "autopark", "autopark --dry-run"} {
		if !slices.Contains(names, want) {
			t.Errorf("no key gives %q; got:\n%s", want, strings.Join(names, "\n"))
		}
	}
	for i, args := range all {
		t.Run(names[i], func(t *testing.T) {
			w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0", "BATON_QUIET": "1"})
			host.Mux = &fake.Mux{}
			life.TTY = func() bool { return true } // the wizards need one
			life.Line = func(string, io.Writer) (string, bool) { return "answer", true }
			ok := must(t)
			for _, title := range []string{"first", "second"} {
				ok(w.run("epic", "new", "--local", title))
			}
			code, out, errw := w.run(args...)
			t.Logf("exit %d: %s", code, errw)
			low := strings.ToLower(errw + out)
			for _, bad := range []string{"unknown", "usage", "not found", "retired"} {
				if strings.Contains(low, bad) {
					t.Errorf("exit %d, %q: %s%s", code, bad, out, errw)
				}
			}
			if strings.Count(errw, "\n") > 1 {
				t.Errorf("more than one status line: %q", errw)
			}
		})
	}
}

// x: a dirty worktree is refused, a clean and merged one closes.
func TestHubClose(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	ok(w.run("new", "-", "gone", "--repo", "api", "--no-open"))
	var args []string
	for _, v := range hubVectors(t, hub.Row{Kind: "task", Key: "gone"}, nil) {
		if v[0] == "close" {
			args = v
		}
	}
	tree := filepath.Join(w.root, "gone", "api")
	w.vcs.Dirt[tree] = 1
	if code, _, errw := w.run(args...); code == 0 || !strings.Contains(errw, "pending changes") {
		t.Errorf("a dirty worktree: %d %s", code, errw)
	}
	if _, err := os.Stat(tree); err != nil {
		t.Errorf("the dirty worktree is gone: %v", err)
	}
	w.vcs.Dirt = map[string]int{}
	ok(w.run(args...))
	if _, err := os.Stat(tree); err == nil {
		t.Error("the worktree is still there")
	}
}

// S on an epic: its active tasks only.
func TestEpicSyncOfAnEpic(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	id := outLine(ok(w.run("epic", "new", "--local", "Billing")))
	if out := ok(w.run("epic", "sync", id)); !strings.Contains(out, "no active task to sync") {
		t.Errorf("an epic without tasks: %q", out)
	}
	for _, n := range []string{"one", "two", "old"} {
		ok(w.run("new", "-", n, "--repo", "api", "--no-open", "--epic", id))
	}
	ok(w.run("stage", "old", "discarded"))
	if s := memory.TaskStage(read(t, filepath.Join(w.root, "old", "TASK.md")), ""); s != "discarded" {
		t.Fatalf("stage of old: %q", s)
	}
	if out := ok(w.run("epic", "sync", id)); !strings.Contains(out, "2 task(s) synced") {
		t.Errorf("epic sync: %q", out)
	}
	if out := ok(w.run("epic", "sync", "nope")); !strings.Contains(out, "task not found: nope") {
		t.Errorf("unknown: %q", out)
	}
}
