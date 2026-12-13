package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

const oldNote = `---
title: "t"
epic: e1
---
# t

## Next step
x

## Log
Older entries: LOG.md (` + "`task log`" + ` adds one and moves the oldest there).
- 2026-12-12 10:00 one
`

const settings = `{
  "permissions": {
    "deny": ["Bash(task close:*)"]
  },
  "hooks": {}
}
`

func put(t *testing.T, p, txt string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateTask(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "t1")
	put(t, filepath.Join(dir, "TASK.md"), oldNote)
	put(t, filepath.Join(dir, "LOG.md"), "# Log — t1\n")
	put(t, filepath.Join(dir, ".task", "state.json"), "{}\n")
	put(t, filepath.Join(dir, "analises", "a.md"), "a\n")
	put(t, filepath.Join(dir, "repo", ".git"), "gitdir: x\n")
	put(t, filepath.Join(dir, "qa", "notes.txt"), "stays\n")
	put(t, filepath.Join(dir, "CLAUDE.md"), "# Task t1\n\n@TASK.md\n\n- rules\n")
	put(t, filepath.Join(dir, ".claude", "settings.json"), settings)
	s := New([]string{root}, vault)

	m, err := s.PlanTask("t1")
	if err != nil || m.Done || m.Conflict != "" {
		t.Fatalf("%+v %v", m, err)
	}
	var whats []string
	for _, mv := range m.Moves {
		whats = append(whats, mv.What)
	}
	if strings.Join(whats, " ") != "log state analises note claude" {
		t.Errorf("steps: %v", whats)
	}
	if !exists(filepath.Join(dir, "TASK.md")) || exists(filepath.Join(vault, "tasks")) {
		t.Fatal("a plan changes nothing")
	}
	if err := s.Migrate(m); err != nil {
		t.Fatal(err)
	}
	nd := filepath.Join(vault, "tasks", "t1")
	for _, p := range []string{"t1.md", "t1.log.md", ".task/state.json", "analises/a.md"} {
		if !isFile(filepath.Join(nd, p)) {
			t.Errorf("not moved: %s", p)
		}
	}
	for _, p := range []string{"TASK.md", "LOG.md", ".task", "analises"} {
		if exists(filepath.Join(dir, p)) {
			t.Errorf("left behind: %s", p)
		}
	}
	for _, p := range []string{"repo/.git", "qa/notes.txt", "CLAUDE.md"} {
		if !exists(filepath.Join(dir, p)) {
			t.Errorf("the code folder keeps %s", p)
		}
	}
	n, _ := ReadNote(filepath.Join(nd, "t1.md"))
	if !strings.Contains(n, "epic: \"[[e1]]\"\n") || !strings.Contains(n, "Older entries: [[t1.log]] (") {
		t.Errorf("note:\n%s", n)
	}
	c, _ := ReadNote(filepath.Join(dir, "CLAUDE.md"))
	if strings.Contains(c, "@TASK.md") || !strings.Contains(c, filepath.Join(nd, "t1.md")) {
		t.Errorf("CLAUDE.md:\n%s", c)
	}
	if j, _ := ReadNote(filepath.Join(dir, ".claude", "settings.json")); j != settings {
		t.Errorf("settings changed:\n%s", j)
	}
	r, err := s.Task(".", filepath.Join(dir, "repo"))
	if err != nil || r.NoteDir != nd || !HasState(r.NoteDir) {
		t.Errorf("after: %+v %v", r, err)
	}

	// again: nothing to do
	if m, err := s.PlanTask("t1"); err != nil || !m.Done || len(m.Moves) != 0 {
		t.Errorf("idempotent: %+v %v", m, err)
	}
	if tasks, _ := s.Pending(); len(tasks) != 0 {
		t.Errorf("pending: %v", tasks)
	}
}

func TestMigrateEpicAndConflicts(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	ed := filepath.Join(root, "_epics", "e1")
	put(t, filepath.Join(ed, "EPIC.md"), "---\nref: 9\n---\n# e1\n")
	put(t, filepath.Join(ed, "CLAUDE.md"), "# Epic\n\n@EPIC.md\n")
	s := New([]string{root}, vault)
	if _, e := s.Pending(); len(e) != 1 {
		t.Errorf("pending epics: %v", e)
	}
	m, err := s.PlanEpic("e1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(m); err != nil {
		t.Fatal(err)
	}
	if s.EpicNote("e1") != VaultEpic(vault, "e1") || exists(filepath.Join(ed, "EPIC.md")) || !isFile(filepath.Join(ed, "CLAUDE.md")) {
		t.Error("epic not moved")
	}
	if _, id, ok := s.Epic("9"); !ok || id != "e1" {
		t.Error("epic by ref after the move")
	}

	// a note in both places stops the migration before it moves anything
	put(t, OldTask(root, "t2"), "# old\n")
	put(t, VaultTask(vault, "t2"), "# new\n")
	m, _ = s.PlanTask("t2")
	if m.Conflict == "" || s.Migrate(m) == nil || !isFile(OldTask(root, "t2")) {
		t.Errorf("conflict: %+v", m)
	}
	// no vault for the space
	if _, err := New([]string{root}).PlanTask("t2"); err == nil || !strings.Contains(err.Error(), "no notes vault") {
		t.Errorf("no vault: %v", err)
	}
}

func TestNoteForVault(t *testing.T) {
	for in, want := range map[string]string{
		"---\nepic: e1\n---\nepic: body\n": "---\nepic: \"[[e1]]\"\n---\nepic: body\n",
		"---\nepic: \"e1\"\n---\n":         "---\nepic: \"[[e1]]\"\n---\n",
		"---\nepic: \"[[e1]]\"\n---\n":     "---\nepic: \"[[e1]]\"\n---\n",
		"---\nepic: \n---\n":               "---\nepic: \n---\n",
		"# no front matter\nepic: e1\n":    "# no front matter\nepic: e1\n",
	} {
		if got := NoteForVault(in, "/v/tasks/t/t.md"); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

// A writer that resolved the task before the migration writes to the vault, never to the old folder (f3): one
// waiting on the state's lock while .task/ and the note move, one that starts after with the old Ref.
func TestMigrateStaleWriter(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "t1")
	put(t, filepath.Join(dir, "TASK.md"), oldNote)
	put(t, filepath.Join(dir, ".task", "state.json"), `{"stage": "build", "stage_log": [], "ready": null, "rounds": 0}`+"\n")
	s := New([]string{root}, vault)
	old, err := s.Task("t1", root)
	if err != nil || old.NoteDir != dir {
		t.Fatalf("%+v %v", old, err)
	}
	m, err := s.PlanTask("t1")
	if err != nil {
		t.Fatal(err)
	}
	nd := filepath.Join(vault, "tasks", "t1")

	// the migration holds the state's lock (as Migrate does) while a writer waits on it
	unlock, err := s.lock(Path(dir, StateFile))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.UpdateState(old.NoteDir, func(st model.State) (model.State, []string, error) {
			st.Rounds = 7
			return st, nil, nil
		})
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // the writer is waiting on the lock
	for _, mv := range m.Moves {
		var err error
		switch mv.What {
		case "note":
			err = moveNote(mv.From, mv.To)
		case "claude":
		default:
			err = move(mv.From, mv.To)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, ".task")) {
		t.Error("the waiting writer recreated the old .task/")
	}
	if st, err := s.State(nd); err != nil || st.Rounds != 7 {
		t.Errorf("the write in the vault: %+v %v", st, err)
	}

	// after it, writers holding the old Ref: state, findings, the Log
	if _, err := s.UpdateReview(old.NoteDir, func(f []model.Finding) ([]model.Finding, error) {
		return append(f, model.Finding{ID: "f1", Summary: "x"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Log(old.Note, "late line", time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC), 0); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".task", "TASK.md"} {
		if exists(filepath.Join(dir, p)) {
			t.Errorf("a stale writer recreated %s", p)
		}
	}
	if !isFile(Path(nd, ReviewFile)) {
		t.Error("findings not in the vault")
	}
	if n, _ := ReadNote(filepath.Join(nd, "t1.md")); !strings.Contains(n, "late line") {
		t.Errorf("the Log line not in the vault note:\n%s", n)
	}
}
