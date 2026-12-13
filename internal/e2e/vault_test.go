package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The two layouts side by side (ported from vault.sh): a task whose note lives in the code folder (TASK.md, .task/)
// and one moved into the notes vault by `doctor migrate` (tasks/<id>/<id>.md, its .task/ beside it). The cycle runs
// on both, from the code folder and from the note's folder alike; status, list and stats see both. Creating tasks
// and epics in the vault (`new`, `epic new`) is ported by Phase 5a: its cases join this file then.
func TestVaultAndOldLayout(t *testing.T) {
	w := newWorld(t)
	vault := filepath.Join(w.T, "vault")
	must(t, os.MkdirAll(vault, 0o755))
	w.env["BATON_NOTES"] = vault
	w.env["BATON_MUX"] = "none" // the migration reads the agents: none's registry is empty, herdr's would be down
	for _, id := range []string{"t1", "old"} {
		dir := filepath.Join(w.Root, id)
		w.copyFixture("t1", dir)
		w.gitRepo(filepath.Join(dir, "repo"), "feature/"+id)
	}
	old := filepath.Join(w.Root, "old", "TASK.md")
	b, err := os.ReadFile(old)
	must(t, err)
	must(t, os.WriteFile(old, []byte(strings.Replace(strings.Replace(string(b), "# t1", "# old", 1), "Parity task", "Old task", 1)), 0o644))

	// t1 into the vault: a dry run first, then --apply
	dry := w.ok(w.Root, nil, "doctor", "migrate", "t1")
	if _, err := os.Stat(filepath.Join(vault, "tasks", "t1", "t1.md")); err == nil || !strings.Contains(dry.Out, "dry run") {
		t.Fatalf("the dry run moved the note, or did not say so: %s", dry.Out)
	}
	w.ok(w.Root, nil, "doctor", "migrate", "t1", "--apply")
	note := filepath.Join(vault, "tasks", "t1", "t1.md")
	if _, err := os.Stat(note); err != nil {
		t.Fatalf("t1 not in the vault: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Root, "t1", "TASK.md")); err == nil {
		t.Fatal("t1's TASK.md is still in the code folder")
	}
	if _, err := os.Stat(filepath.Join(w.Root, "t1", "repo", ".git")); err != nil {
		t.Fatal("the worktree must stay in the code folder")
	}
	gits, _ := filepath.Glob(filepath.Join(vault, "*", "*", ".git"))
	if len(gits) > 0 {
		t.Fatalf("a .git in the vault: %v", gits)
	}

	for _, tc := range []struct {
		id, dir, note, state string
	}{
		{"t1", filepath.Join(w.Root, "t1", "repo"), note, filepath.Join(vault, "tasks", "t1", ".task")},
		{"old", filepath.Join(w.Root, "old"), old, filepath.Join(w.Root, "old", ".task")},
	} {
		t.Run(tc.id, func(t *testing.T) {
			d := tc.dir
			w.ok(d, nil, "stage", ".", "build")
			w.ok(d, nil, "accept", ".", "add", "it works", "--step", "run it")
			w.ok(d, nil, "ready", ".", "build", "--note", "plan: x", "--check", "yes: e2e")
			w.ok(d, nil, "approve", ".")
			w.ok(d, nil, "map", ".", "add-node", "api", "service", "The API")
			w.ok(d, nil, "map", ".", "set", "api", "doing")
			w.ok(d, nil, "log", ".", "built it")
			w.ok(d, nil, "ready", ".", "check", "--note", "built")
			w.ok(d, nil, "review-finding", ".", "add", "minor", "x.go", "naming")
			// the note's own folder is the task too
			w.ok(filepath.Dir(tc.note), nil, "ready", ".", "check", "--note", "review done")

			body, err := os.ReadFile(tc.note)
			must(t, err)
			for _, want := range []string{"stage: check", "- stage check · check: test · acceptance 0/1 · 1 open finding",
				"- finding f1 minor x.go: naming", "check: review done"} {
				if !strings.Contains(string(body), want) {
					t.Errorf("the note lacks %q:\n%s", want, body)
				}
			}
			// the Log keeps TASK_LOG_KEEP (4) entries; the older ones moved to the log file beside the note
			logs, _ := filepath.Glob(filepath.Join(filepath.Dir(tc.note), "*.md"))
			var all string
			for _, l := range logs {
				b, _ := os.ReadFile(l)
				all += string(b)
			}
			if !strings.Contains(all, "built it") || len(logs) != 2 {
				t.Errorf("the Log entry \"built it\" was lost, or no log file beside the note: %v", logs)
			}
			var st map[string]any
			sb, err := os.ReadFile(filepath.Join(tc.state, "state.json"))
			must(t, err)
			must(t, json.Unmarshal(sb, &st))
			if _, has := st["stage"]; has || st["plan_approved"] != true {
				t.Errorf("state.json: the stage lives in the front matter only, the approval here: %s", sb)
			}
			for _, f := range []string{"acceptance.json", "review.json", "map.json"} {
				if _, err := os.Stat(filepath.Join(tc.state, f)); err != nil {
					t.Errorf("%s not beside the note: %v", f, err)
				}
			}
		})
	}

	st := w.ok(w.Root, nil, "status").Out
	ls := w.ok(w.Root, nil, "list", "--json").Out
	stats := w.ok(w.Root, nil, "stats", "--json").Out
	for _, out := range []string{st, ls, stats} {
		if !strings.Contains(out, "t1") || !strings.Contains(out, "old") {
			t.Errorf("a layout is missing:\n%s", out)
		}
	}
	if !strings.Contains(ls, `"dir": "`+filepath.Join(w.Root, "t1")+`"`) {
		t.Errorf("list: t1's dir is its code folder:\n%s", ls)
	}
}
