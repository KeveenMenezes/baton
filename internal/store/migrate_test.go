package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/memory"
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
	if strings.Join(whats, " ") != "log state analises note claude fields" {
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
	if !strings.Contains(n, "epic: \"[[e1]]\"\n") || !strings.Contains(n, "Older entries: [[t1.log]] (") ||
		!strings.Contains(n, "stage: \"\"\nrepos: [repo]\n---\n") {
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
	if ps, err := s.PlanAll(); err != nil || len(ps) != 1 || ps[0].ID != "t1" || !ps[0].Done {
		t.Errorf("all: %+v %v (the vault's own task, done)", ps, err)
	}
}

// A note already in the vault, in the older format (ADR 0008): status: becomes stage: (from state.json, which
// drops its copy), repos: is written, an epic's Tasks block becomes the Bases view; then nothing is left to do.
func TestMigrateConvert(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	s := New([]string{root}, vault)
	put(t, filepath.Join(root, "t1", "api", ".git"), "gitdir: x\n")
	put(t, VaultTask(vault, "t1"), "---\ntitle: \"t\"\nstatus: active\nepic: \"[[e1]]\"\n---\n# t1\n")
	nd := filepath.Join(vault, "tasks", "t1")
	put(t, Path(nd, StateFile), `{"stage": "check", "stage_log": [], "ready": null, "rounds": 2, "x": [1]}`+"\n")
	put(t, VaultTask(vault, "t2"), "---\nstatus: closed\nclosed: 2026-12-01\n---\n# t2\n")
	put(t, Path(filepath.Join(vault, "tasks", "t2"), StateFile), `{"stage": "discarded"}`+"\n")
	put(t, VaultEpic(vault, "e1"), "---\nstatus: active\n---\n# e1\n\n## Tasks\n<!-- tasks:start -->\n- `t1` active\n<!-- tasks:end -->\n\n## Shared decisions\n")

	ps, err := s.PlanAll()
	var ids []string
	for _, m := range ps {
		ids = append(ids, m.Kind+" "+m.ID)
	}
	if err != nil || strings.Join(ids, ", ") != "epic e1, task t1, task t2" {
		t.Fatalf("all: %v %v", ids, err)
	}
	for _, c := range []struct{ kind, id, steps string }{
		{"task", "t1", "fields stage"}, {"task", "t2", "fields stage"}, {"epic", "e1", "view"},
	} {
		plan := s.PlanTask
		if c.kind == "epic" {
			plan = s.PlanEpic
		}
		m, err := plan(c.id)
		if err != nil {
			t.Fatal(err)
		}
		var whats []string
		for _, mv := range m.Moves {
			whats = append(whats, mv.What)
		}
		if strings.Join(whats, " ") != c.steps {
			t.Errorf("%s steps: %v", c.id, whats)
		}
		if err := s.Migrate(m); err != nil {
			t.Fatal(err)
		}
		if m, _ := plan(c.id); !m.Done {
			t.Errorf("%s again: %+v", c.id, m.Moves)
		}
	}
	n, _ := ReadNote(VaultTask(vault, "t1"))
	if n != "---\ntitle: \"t\"\nstage: check\nepic: \"[[e1]]\"\nrepos: [api]\n---\n# t1\n" {
		t.Errorf("t1:\n%s", n)
	}
	if j, _ := ReadNote(Path(nd, StateFile)); strings.Contains(j, `"stage":`) || !strings.Contains(j, `"rounds": 2`) || !strings.Contains(j, `"x": [`) {
		t.Errorf("state.json:\n%s", j)
	}
	if st, _ := s.State(nd); st.Stage != "check" || st.Rounds != 2 {
		t.Errorf("state: %+v", st)
	}
	if n, _ := ReadNote(VaultTask(vault, "t2")); n != "---\nstage: discarded\nclosed: 2026-12-01\n---\n# t2\n" {
		t.Errorf("t2:\n%s", n)
	}
	e, _ := ReadNote(VaultEpic(vault, "e1"))
	if strings.Contains(e, "tasks:start") || !strings.Contains(e, "## Tasks\n```base\n") || !strings.Contains(e, "    - epic == this\n") ||
		!strings.HasSuffix(e, "```\n\n## Shared decisions\n") {
		t.Errorf("epic:\n%s", e)
	}
}

// Two spaces may share an id (each has its 0-loose epic): each copy is planned and moves to its own space's vault.
func TestPreferSameIDInTwoSpaces(t *testing.T) {
	r1, r2 := t.TempDir(), t.TempDir()
	for _, r := range []string{r1, r2} {
		put(t, filepath.Join(r, "_epics", "0-loose", "EPIC.md"), "# epic\n")
		put(t, OldTask(r, "t1"), "# t1\n")
	}
	for _, c := range []struct {
		prefer int
		root   string
	}{{0, r1}, {1, r2}, {7, r1}} {
		s := New([]string{r1, r2})
		s.Prefer = c.prefer
		if i, id, ok := s.Epic("0-loose"); !ok || id != "0-loose" || s.Roots[i] != c.root {
			t.Errorf("prefer %d: epic in %d", c.prefer, i)
		}
		if n := s.EpicNote("0-loose"); n != filepath.Join(c.root, "_epics", "0-loose", "EPIC.md") {
			t.Errorf("prefer %d: epic note %s", c.prefer, n)
		}
		if r, err := s.Task("t1", "/"); err != nil || r.Dir != filepath.Join(c.root, "t1") {
			t.Errorf("prefer %d: task %+v", c.prefer, r)
		}
	}
}

func TestMigrateSameIDInTwoSpaces(t *testing.T) {
	r1, v1, r2, v2 := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	put(t, filepath.Join(r1, "_epics", "0-loose", "EPIC.md"), "# work\n")
	put(t, filepath.Join(r2, "_epics", "0-loose", "EPIC.md"), "# personal\n")
	put(t, OldTask(r2, "t1"), "# t1\n")
	s := New([]string{r1, r2}, v1, v2)
	ps, err := s.PlanAll()
	if err != nil || len(ps) != 3 {
		t.Fatalf("all: %+v %v", ps, err)
	}
	if ps[0].NoteDir != filepath.Join(v1, "epics", "0-loose") || ps[1].NoteDir != filepath.Join(v2, "epics", "0-loose") ||
		ps[2].NoteDir != filepath.Join(v2, "tasks", "t1") {
		t.Errorf("plans: %s %s %s", ps[0].NoteDir, ps[1].NoteDir, ps[2].NoteDir)
	}
	each, err := s.PlanEach("0-loose")
	if err != nil || len(each) != 2 {
		t.Fatalf("each: %+v %v", each, err)
	}
	for _, m := range each {
		if err := s.Migrate(m); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := ReadNote(VaultEpic(v1, "0-loose")); n != "# work\n" {
		t.Errorf("work: %q", n)
	}
	if n, _ := ReadNote(VaultEpic(v2, "0-loose")); n != "# personal\n" {
		t.Errorf("personal: %q", n)
	}
	if ps, _ := s.PlanAll(); !ps[0].Done || !ps[1].Done || ps[2].Done {
		t.Errorf("again: %+v", ps)
	}
	if _, err := s.PlanEach("nope"); err == nil || err.Error() != "no task or epic nope" {
		t.Errorf("unknown: %v", err)
	}
}

func TestMigrateEpicAndConflicts(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	ed := filepath.Join(root, "_epics", "e1")
	put(t, filepath.Join(ed, "EPIC.md"), "---\nref: 9\n---\n# e1\n")
	put(t, filepath.Join(ed, "CLAUDE.md"), "# Epic\n\n@EPIC.md\n")
	s := New([]string{root}, vault)
	if ps, err := s.PlanAll(); err != nil || len(ps) != 1 || ps[0].Kind != "epic" {
		t.Errorf("all: %+v %v", ps, err)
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
		"---\nepic: -\n---\n":              "---\nepic: -\n---\n", // no epic: no wikilink to a note "-"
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
			st.Stage = model.StageCheck // f2: the stage lands in the vault note, where the task is now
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
		case "fields": // as Migrate: the note gets the stage state.json had
			err = s.editField(mv.From, func(t string) string { return memory.TaskForVault(t, "build", nil) })
		case "stage":
			err = rewrite(mv.From, func(b []byte) ([]byte, error) { return dropKey(b, "stage") })
		case "claude", "view": // rewrites in place, not moves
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
	if st, err := s.State(nd); err != nil || st.Rounds != 7 || st.Stage != model.StageCheck {
		t.Errorf("the write in the vault: %+v %v", st, err)
	}
	if n := mustRead(t, filepath.Join(nd, "t1.md")); !strings.Contains(n, "\nstage: check\n") {
		t.Errorf("the stage of the waiting writer is not in the vault note:\n%s", n)
	}
	if j := mustRead(t, Path(nd, StateFile)); strings.Contains(j, `"stage"`) {
		t.Errorf("the vault state.json kept a stage:\n%s", j)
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
