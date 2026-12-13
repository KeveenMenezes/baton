package store

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
)

var at = time.Date(2026, 12, 12, 10, 0, 0, 0, time.FixedZone("-03", -3*3600))

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newTask makes a root with one task folder and returns the store and the folder.
func newTask(t *testing.T, id string) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte("# "+id+"\n\n## Next step\nx\n\n## Log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return New([]string{root}), dir
}

func TestJSONFormat(t *testing.T) {
	for _, name := range []string{"stage-build.json", "ready-plan.json", "unknown.json"} {
		in := golden(t, name)
		v, err := parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(v.indent()); got != in {
			t.Errorf("%s: parse + indent is not jq's output:\n%s", name, got)
		}
	}
	v, _ := parse([]byte(`{"a": [1, {"b": "é\u0001\"\\"}], "c": {}, "d": []}`))
	if got, want := v.compact(), `{"a": [1, {"b": "é\u0001\"\\"}], "c": {}, "d": []}`; got != want {
		t.Errorf("compact: %s", got)
	}
}

// The state.json of the bash filters (testdata, made with jq from cmd_stage and cycle_set_ready).
func TestStateMatchesBash(t *testing.T) {
	s, dir := newTask(t, "t1")
	if HasState(dir) {
		t.Fatal("no state yet")
	}
	_, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		o := cycle.SetStage(st, "t1", model.StageBuild, "user", true, cycle.Facts{}, at)
		return o.State, StageKeys, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := Path(dir, StateFile)
	if got := mustRead(t, p); got != golden(t, "stage-build.json") {
		t.Errorf("stage build:\n%s", got)
	}
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		st.Ready = &model.Ready{Next: model.StageCheck, From: st.Stage, Stamp: model.Stamp{At: "x", TS: 5}, Note: `plan: é <b> "q"`,
			Kind: "plan", Check: "no"}
		return st, nil, nil
	})
	if got := mustRead(t, p); got != golden(t, "ready-plan.json") {
		t.Errorf("ready:\n%s", got)
	}
	st, _ := s.State(dir)
	if st.Ready.Note != `plan: é <b> "q"` || st.Stage != model.StageBuild || len(st.StageLog) != 1 || st.EnvBlocked == nil {
		t.Errorf("read back: %+v", st)
	}
}

func TestStateKeepsUnknown(t *testing.T) {
	s, dir := newTask(t, "t1")
	p := Path(dir, StateFile)
	in := golden(t, "unknown.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(in), 0o644)
	noop := func(st model.State) (model.State, []string, error) { return st, nil, nil }
	if _, err := s.UpdateState(dir, noop); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, p); got != in {
		t.Errorf("a no-op update changed the file:\n%s", got)
	}
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		st = cycle.NormalizeState(st)
		st.Ready = &model.Ready{Next: model.StageCheck}
		return st, nil, nil
	})
	got := mustRead(t, p)
	for _, want := range []string{`"stage": "build",`, `"x": {`, `2.50`, `"stage": "build",` + "\n      \"from\": null", `"note": "kept"`, `"pr_round": true`, `"next": "check"`} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "plan_approved") || strings.Contains(got, "check_why") {
		t.Errorf("zero fields the update did not write appeared:\n%s", got)
	}
}

func TestAcceptanceAndReview(t *testing.T) {
	s, dir := newTask(t, "t1")
	_, err := s.UpdateAcceptance(dir, func(a []model.Criterion) ([]model.Criterion, error) {
		a, _ = cycle.AddCriterion(a, "works", []string{"run"})
		a, _, _, err := cycle.Verdict(a, "t1", "a1", false, "flaky", "x")
		return a, err
	})
	if err != nil {
		t.Fatal(err)
	}
	p := Path(dir, AcceptanceFile)
	want := "[\n  {\n    \"id\": \"a1\",\n    \"description\": \"works\",\n    \"steps\": [\n      \"run\"\n    ],\n    \"passes\": false,\n" +
		"    \"at\": \"x\",\n    \"note\": \"flaky\"\n  }\n]\n"
	if got := mustRead(t, p); got != want {
		t.Errorf("acceptance:\n%s", got)
	}
	_, _ = s.UpdateAcceptance(dir, func(a []model.Criterion) ([]model.Criterion, error) {
		a, _, _, err := cycle.Verdict(a, "t1", "a1", true, "", "y")
		return a, err
	})
	if got := mustRead(t, p); strings.Contains(got, "note") || !strings.Contains(got, `"at": "y"`) {
		t.Errorf("a verdict without a note deletes the old one:\n%s", got)
	}
	_, _ = s.UpdateReview(dir, func(r []model.Finding) ([]model.Finding, error) {
		r, _, err := cycle.AddFinding(r, "minor", "README.md", "typo", "")
		return r, err
	})
	want = "[\n  {\n    \"id\": \"f1\",\n    \"severity\": \"minor\",\n    \"file\": \"README.md\",\n    \"line\": null,\n" +
		"    \"summary\": \"typo\",\n    \"status\": \"open\",\n    \"sha\": \"\"\n  }\n]\n"
	if got := mustRead(t, Path(dir, ReviewFile)); got != want {
		t.Errorf("review:\n%s", got)
	}
}

func TestMapFile(t *testing.T) {
	s, dir := newTask(t, "t1")
	p := Path(dir, MapFile)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(`{"nodes": [{"id": "a", "kind": "api", "label": "A", "status": "pronto"}], "edges": [], "title": "x"}`), 0o644)
	m, err := s.UpdateMap(dir, func(m cycle.Map) (cycle.Map, bool, error) {
		m, err := m.AddNode(cycle.Node{ID: "b", Kind: "data", Label: "B", Status: "planned"})
		if err != nil {
			return m, false, err
		}
		m, _, err = m.AddEdge("b", "a")
		return m, true, err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "nodes": [
    {
      "id": "a",
      "kind": "api",
      "label": "A",
      "status": "pronto"
    },
    {
      "id": "b",
      "kind": "data",
      "label": "B",
      "summary": "",
      "status": "planned",
      "link": ""
    }
  ],
  "edges": [
    {
      "from": "b",
      "to": "a"
    }
  ],
  "title": "x"
}
`
	if got := mustRead(t, p); got != want {
		t.Errorf("map:\n%s", got)
	}
	if got := OrderJSON(m); !strings.HasPrefix(got, `[{"id": "a", "kind": "api", "label": "A", "summary": "", "status": "pronto", "link": "", "shown": `) {
		t.Errorf("order --json: %s", got)
	}
}

func TestResolve(t *testing.T) {
	s, dir := newTask(t, "8880-x")
	root := filepath.Dir(dir)
	epic := filepath.Join(root, "_epics", "e1")
	_ = os.MkdirAll(filepath.Join(dir, "repo", "sub"), 0o755)
	_ = os.MkdirAll(epic, 0o755)
	_ = os.WriteFile(filepath.Join(epic, "EPIC.md"), []byte("# e1\n"), 0o644)
	_ = os.Symlink(dir, filepath.Join(root, "old-name"))

	if r, err := s.Task(".", filepath.Join(dir, "repo", "sub")); err != nil || r.ID != "8880-x" || r.Dir != dir {
		t.Errorf("task of a subfolder: %+v %v", r, err)
	}
	if _, err := s.Task(".", root); !errors.Is(err, ErrNotInTask) {
		t.Errorf("outside: %v", err)
	}
	if _, err := s.Task("nope", root); err == nil || err.Error() != "task not found: nope (task list --all)" {
		t.Errorf("unknown: %v", err)
	}
	for where, want := range map[string]string{"8880-x": dir + "/TASK.md", "e1": epic + "/EPIC.md", "repo/sub": dir + "/TASK.md",
		dir + "/TASK.md": dir + "/TASK.md"} {
		if got, err := s.Note(where, dir); err != nil || got != want {
			t.Errorf("Note(%s) = %s %v", where, got, err)
		}
	}
	if _, err := s.Note("zz", dir); err == nil || err.Error() != "no task or epic note for zz" {
		t.Error(err)
	}
	if got := s.Notes(); len(got) != 2 {
		t.Errorf("notes (the symlink skipped): %v", got)
	}
}

// No Log entry is lost when writers race on one note (a7, the Go side; the script races baton against the bash).
func TestLogConcurrent(t *testing.T) {
	s, dir := newTask(t, "t1")
	note := filepath.Join(dir, "TASK.md")
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Log(note, fmt.Sprintf("entry %02d", i), at, 8); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	all := mustRead(t, note) + mustRead(t, filepath.Join(dir, "LOG.md"))
	for i := range 40 {
		if n := strings.Count(all, fmt.Sprintf("entry %02d\n", i)); n != 1 {
			t.Errorf("entry %02d found %d times", i, n)
		}
	}
	if !strings.HasPrefix(mustRead(t, filepath.Join(dir, "LOG.md")), "# Log — t1\n") {
		t.Error("LOG.md header")
	}
}

func TestStateConcurrent(t *testing.T) {
	s, dir := newTask(t, "t1")
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
				return cycle.SetStage(st, "t1", model.StageBuild, "user", true, cycle.Facts{}, at).State, StageKeys, nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if st, err := s.State(dir); err != nil || len(st.StageLog) != 30 {
		t.Errorf("every stage_log entry kept: %d %v", len(st.StageLog), err)
	}
}

func TestLockBusy(t *testing.T) {
	s, dir := newTask(t, "t1")
	s.Wait = 50 * time.Millisecond
	p := Path(dir, StateFile)
	unlock, err := s.lock(p)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) { return st, nil, nil }); err == nil ||
		err.Error() != "busy: "+p+".lock" {
		t.Errorf("held lock: %v", err)
	}
}

func TestHeadSHA(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	_, dir := newTask(t, "t1")
	repo := filepath.Join(dir, "repo")
	git := func(args ...string) string {
		c := exec.Command("git", append([]string{"-C", repo}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	_ = os.MkdirAll(repo, 0o755)
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "x")
	want := git("rev-parse", "HEAD")[:7]
	if got := HeadSHA(repo); got != want {
		t.Errorf("loose ref: %s want %s", got, want)
	}
	git("pack-refs", "--all")
	if got := FindingSHA(dir, "repo/a.go:3"); got != want {
		t.Errorf("packed ref: %s", got)
	}
	wt := filepath.Join(dir, "wt")
	git("worktree", "add", "-q", "-b", "feature", wt)
	if got := FindingSHA(dir, "README.md"); got != want {
		t.Errorf("first worktree: %s", got)
	}
	if got := HeadSHA(wt); got != want {
		t.Errorf("linked worktree: %s", got)
	}
}

func TestOutputs(t *testing.T) {
	s, dir := newTask(t, "t1")
	if got, err := s.StateJSON(dir, "t1"); err != nil || got != `{"id":"t1","stage":null,"stage_log":[],"ready":null,"rounds":0}` {
		t.Errorf("fresh state: %s %v", got, err)
	}
	_ = os.MkdirAll(filepath.Join(dir, ".task"), 0o755)
	old := `{"stage": "review", "x": [1, {"a": "b c"}], "stage_log": [{"stage": "dev", "from": null}], "ready": {"next": "pr", "from": "test"}}`
	_ = os.WriteFile(Path(dir, StateFile), []byte(old), 0o644)
	want := `{"id":"t1","stage":"check","x":[1,{"a":"b c"}],"stage_log":[{"stage":"build","from":null}],"ready":{"next":"ship","from":"check"}}`
	if got, err := s.StateJSON(dir, "t1"); err != nil || got != want {
		t.Errorf("older names, unknown keys and nulls:\n got %s\nwant %s (%v)", got, want, err)
	}

	if b, err := Raw(dir, ReviewFile, "[]"); err != nil || string(b) != "[]\n" {
		t.Errorf("Raw without the file: %q %v", b, err)
	}
	if err := EnsureList(dir, ReviewFile); err != nil || mustRead(t, Path(dir, ReviewFile)) != "[]\n" {
		t.Errorf("EnsureList: %v", err)
	}
	_ = os.WriteFile(Path(dir, ReviewFile), []byte(`[{"id": "f1"}]`), 0o644)
	if err := EnsureList(dir, ReviewFile); err != nil || mustRead(t, Path(dir, ReviewFile)) != `[{"id": "f1"}]` {
		t.Errorf("EnsureList leaves a list alone: %v", err)
	}

	effs := filepath.Join(dir, "effects")
	if err := AppendEffects("", "t1", []cycle.Effect{{"relabel"}}); err != nil {
		t.Errorf("no effects file: nothing to do: %v", err)
	}
	_ = AppendEffects(effs, "t1", []cycle.Effect{{"relabel"}, {"say-implementer", "it's \"done\""}})
	_ = AppendEffects(effs, "t1", []cycle.Effect{{"exit", "done", "0"}})
	if got := mustRead(t, effs); got != "[\"t1\",\"relabel\"]\n[\"t1\",\"say-implementer\",\"it's \\\"done\\\"\"]\n[\"t1\",\"exit\",\"done\",\"0\"]\n" {
		t.Errorf("effects, one jq -c line each:\n%s", got)
	}
}

func TestSetAndDelField(t *testing.T) {
	st, dir := newTask(t, "x")
	note := filepath.Join(dir, "TASK.md")
	if err := os.WriteFile(note, []byte("---\nticket: \nsession_reviewer: u1\n---\n# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(note, "previous_reviewer", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := st.DelField(note, "session_reviewer"); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, note); got != "---\nticket: \nprevious_reviewer: u1\n---\n# x\n" {
		t.Errorf("note %q", got)
	}
}

// Both layouts side by side (ADR 0007): a migrated task (note in the vault, code in the root), an old one, a task in
// both (the vault wins), a migrated epic and an old one.
func TestVaultLayout(t *testing.T) {
	root, vault := t.TempDir(), t.TempDir()
	write := func(p, txt string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(VaultTask(vault, "new"), "# new\n")
	write(filepath.Join(root, "new", "repo", "go.mod"), "module x\n")
	write(OldTask(root, "old"), "# old\n")
	write(VaultTask(vault, "both"), "# both (vault)\n")
	write(OldTask(root, "both"), "# both (old)\n")
	write(VaultEpic(vault, "ve"), "---\nref: 77\n---\n# ve\n")
	write(OldEpic(root, "oe"), "# oe\n")
	write(filepath.Join(root, "_epics", "ve", "CLAUDE.md"), "x\n")
	s := New([]string{root}, vault)

	newRef := Ref{ID: "new", Dir: filepath.Join(root, "new"), NoteDir: filepath.Join(vault, "tasks", "new"), Note: VaultTask(vault, "new")}
	oldRef := Ref{ID: "old", Dir: filepath.Join(root, "old"), NoteDir: filepath.Join(root, "old"), Note: OldTask(root, "old")}
	for _, tc := range []struct {
		arg, cwd string
		want     Ref
	}{
		{"new", root, newRef},
		{".", filepath.Join(root, "new", "repo"), newRef},   // the agent's working folder: the code folder
		{".", filepath.Join(root, "new"), newRef},           // its root
		{".", filepath.Join(vault, "tasks", "new"), newRef}, // the note's folder
		{".", filepath.Join(root, "old"), oldRef},           // an old task
		{"both", root, Ref{ID: "both", Dir: filepath.Join(root, "both"), NoteDir: filepath.Join(vault, "tasks", "both"), Note: VaultTask(vault, "both")}},
	} {
		if r, err := s.Task(tc.arg, tc.cwd); err != nil || r != tc.want {
			t.Errorf("Task(%s, %s) = %+v %v", tc.arg, tc.cwd, r, err)
		}
	}
	if !newRef.Migrated() || oldRef.Migrated() {
		t.Error("Migrated")
	}
	for _, cwd := range []string{root, vault, filepath.Join(vault, "tasks")} {
		if _, err := s.Task(".", cwd); !errors.Is(err, ErrNotInTask) {
			t.Errorf("Task(., %s): %v", cwd, err)
		}
	}
	for where, want := range map[string]string{
		"new": VaultTask(vault, "new"), "ve": VaultEpic(vault, "ve"), "oe": OldEpic(root, "oe"),
		filepath.Join(root, "new", "repo"):    VaultTask(vault, "new"),
		filepath.Join(root, "_epics", "ve"):   VaultEpic(vault, "ve"),
		filepath.Join(vault, "epics", "ve"):   VaultEpic(vault, "ve"),
		VaultTask(vault, "both"):              VaultTask(vault, "both"),
		filepath.Join(root, "old", "TASK.md"): OldTask(root, "old"),
	} {
		if got, err := s.Note(where, root); err != nil || got != want {
			t.Errorf("Note(%s) = %s %v", where, got, err)
		}
	}
	var ids []string
	for _, r := range s.Tasks() {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, " ") != "both new old" {
		t.Errorf("tasks: %v", ids)
	}
	if got := s.Notes(); len(got) != 5 {
		t.Errorf("notes: %v", got)
	}
	if i, id, ok := s.Epic("77"); !ok || i != 0 || id != "ve" {
		t.Errorf("epic by ref: %d %s %v", i, id, ok)
	}
	if s.EpicNote("ve") != VaultEpic(vault, "ve") || s.EpicNote("nope") != "" {
		t.Error("EpicNote")
	}
	// the log file follows the note
	if err := s.Log(VaultTask(vault, "new"), "one", at, 0); err != nil {
		t.Fatal(err)
	}
	if LogPath(VaultTask(vault, "new")) != filepath.Join(vault, "tasks", "new", "new.log.md") {
		t.Error(LogPath(VaultTask(vault, "new")))
	}
	// <X>/<X>.md outside <vault>/tasks|epics/<id>/ is not a note: a repo's docs/docs.md, the code root's own
	// tasks/<id>/<id>.md (f1) — from inside them Note walks up to the task's real note
	write(filepath.Join(root, "new", "repo", "docs", "docs.md"), "# docs\n")
	write(filepath.Join(root, "new", "new.md"), "# not the note\n")
	write(filepath.Join(vault, "other", "x", "x.md"), "# x\n")
	for where, want := range map[string]string{
		filepath.Join(root, "new", "repo", "docs"): VaultTask(vault, "new"),
		filepath.Join(root, "new"):                 VaultTask(vault, "new"),
	} {
		if got, err := s.Note(where, root); err != nil || got != want {
			t.Errorf("Note(%s) = %s %v, want %s", where, got, err, want)
		}
	}
	for _, p := range []string{filepath.Join(root, "new", "repo", "docs", "docs.md"), filepath.Join(root, "new", "new.md"),
		filepath.Join(vault, "other", "x", "x.md")} {
		if s.isNote(p) {
			t.Errorf("isNote(%s)", p)
		}
	}
	if !s.isNote(VaultTask(vault, "new")) || !s.isNote(VaultEpic(vault, "ve")) || !s.isNote(OldTask(root, "old")) {
		t.Error("isNote: a real note")
	}
	// named directly (the hooks, with no config): a vault note's shape is enough; docs/docs.md is not one
	if got, err := New([]string{root}).Note(VaultTask(vault, "new"), root); err != nil || got != VaultTask(vault, "new") {
		t.Errorf("a vault note named directly, no vault configured: %s %v", got, err)
	}
	if got, err := New([]string{root}).Note(filepath.Join(root, "new", "repo", "docs", "docs.md"), root); err == nil {
		t.Errorf("docs/docs.md named directly taken for a note: %s", got)
	}
	// without a vault the same store sees only the old layout
	if _, err := New([]string{root}).Task("new", root); err == nil {
		t.Error("a vault task without the vault")
	}
}

// ADR 0008: the stage lives in the note's front matter; state.json drops its copy; an older note still reads.
func TestStageInFrontMatter(t *testing.T) {
	s, dir := newTask(t, "t1")
	note := filepath.Join(dir, "TASK.md")
	_ = os.WriteFile(note, []byte("---\ntitle: \"t1\"\nstatus: done\nparked: 2026-12-10 09:00\n---\n# t1\n"), 0o644)
	p := Path(dir, StateFile)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(`{"stage": "ship", "stage_log": [], "ready": null, "rounds": 2, "x": 1}`+"\n"), 0o644)
	st, err := s.State(dir)
	if err != nil || st.Stage != model.StageDone || st.Rounds != 2 {
		t.Fatalf("an older note whose status says done reads done: %+v %v", st, err)
	}
	if j, _ := s.StateJSON(dir, "t1"); !strings.HasPrefix(j, `{"id":"t1","stage":"done",`) {
		t.Errorf("--json: %s", j)
	}
	// a stage move writes the note (status gone, parked kept) and state.json without stage
	if _, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		st.Stage = model.StageBuild
		return st, nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	n := mustRead(t, note)
	if !strings.Contains(n, "\nstage: build\n") || strings.Contains(n, "status:") || !strings.Contains(n, "parked: ") {
		t.Errorf("note:\n%s", n)
	}
	if j := mustRead(t, p); strings.Contains(j, `"stage":`) || !strings.Contains(j, `"x": 1`) {
		t.Errorf("state.json:\n%s", j)
	}
	if st, _ := s.State(dir); st.Stage != model.StageBuild {
		t.Errorf("read back: %q", st.Stage)
	}
	if j, _ := s.StateJSON(dir, "t1"); !strings.HasPrefix(j, `{"id":"t1","stage":"build",`) {
		t.Errorf("--json: %s", j)
	}
	// no stage yet: an empty value, quoted
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) { st.Stage = ""; return st, nil, nil })
	if n := mustRead(t, note); !strings.Contains(n, "\nstage: \"\"\n") {
		t.Errorf("empty stage:\n%s", n)
	}
	if j, _ := s.StateJSON(dir, "t1"); !strings.HasPrefix(j, `{"id":"t1","stage":null,`) {
		t.Errorf("--json: %s", j)
	}
}

// f3: a transition that keeps the stage (task ready, an approval) does not write the note's: a writer that set it
// under the note's lock only in the meantime (mark_done_if_finished, task close) is not overwritten.
func TestStageKeptIsNotRewritten(t *testing.T) {
	s, dir := newTask(t, "t1")
	note := filepath.Join(dir, "TASK.md")
	_ = os.WriteFile(note, []byte("---\ntitle: \"t1\"\nstage: build\n---\n# t1\n"), 0o644)
	if _, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		// between UpdateState's read of the note and its write: the bash mark_done, under the note's lock only
		if err := s.editField(note, func(t string) string { return memory.SetTaskStage(t, "done") }); err != nil {
			return st, nil, err
		}
		st.Rounds++
		return st, nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if n := mustRead(t, note); !strings.Contains(n, "\nstage: done\n") {
		t.Errorf("the concurrent done was overwritten:\n%s", n)
	}
	if st, _ := s.State(dir); st.Stage != model.StageDone || st.Rounds != 1 {
		t.Errorf("read back: %+v", st)
	}
	// a move still writes it
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) { st.Stage = model.StageShip; return st, nil, nil })
	if n := mustRead(t, note); !strings.Contains(n, "\nstage: ship\n") {
		t.Errorf("a move:\n%s", n)
	}
	// an older note (status:, the stage in state.json) gets its stage: on any write, kept or not
	_ = os.WriteFile(note, []byte("---\ntitle: \"t1\"\nstatus: active\n---\n# t1\n"), 0o644)
	_ = os.WriteFile(Path(dir, StateFile), []byte(`{"stage": "check", "stage_log": [], "ready": null, "rounds": 1}`+"\n"), 0o644)
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) { st.Rounds++; return st, nil, nil })
	if n := mustRead(t, note); !strings.Contains(n, "\nstage: check\n") || strings.Contains(n, "status:") {
		t.Errorf("an older note:\n%s", n)
	}
	if j := mustRead(t, Path(dir, StateFile)); strings.Contains(j, `"stage"`) {
		t.Errorf("state.json:\n%s", j)
	}
}

// A note without a front matter (none of the real ones) keeps the stage in state.json, as before.
func TestStageWithoutFrontMatter(t *testing.T) {
	s, dir := newTask(t, "t1")
	_, _ = s.UpdateState(dir, func(st model.State) (model.State, []string, error) { st.Stage = model.StageCheck; return st, nil, nil })
	if j := mustRead(t, Path(dir, StateFile)); !strings.Contains(j, `"stage": "check"`) {
		t.Errorf("state.json:\n%s", j)
	}
	if st, _ := s.State(dir); st.Stage != model.StageCheck {
		t.Errorf("read back: %q", st.Stage)
	}
}

// An old name left by task relink --rename (a symlink to the new folder) means the new task; a symlink to
// anything else is not a task. Ported from the argument rewrite of bin/task (dotfiles).
func TestTaskOldName(t *testing.T) {
	st, dir := newTask(t, "t2-new")
	root := filepath.Dir(dir)
	if err := os.Symlink(dir, filepath.Join(root, "t2-old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "t2-gone")); err != nil {
		t.Fatal(err)
	}
	r, err := st.Task("t2-old", "/")
	if err != nil || r.ID != "t2-new" || r.Dir != dir {
		t.Fatalf("old name: %+v %v", r, err)
	}
	if _, err := st.Task("t2-gone", "/"); err == nil {
		t.Error("a dangling link is a task")
	}
}

// two roots with an epic of the same id (0-loose): each one's code folder is its own root's.
func TestEpicFoldersPerRoot(t *testing.T) {
	a, b, v := t.TempDir(), t.TempDir(), t.TempDir()
	for _, p := range []string{OldEpic(a, "0-loose"), VaultEpic(v, "0-loose")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\nshort: L\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := New([]string{a, b}, "", v).EpicFolders()
	want := []EpicFolder{
		{ID: "0-loose", Note: OldEpic(a, "0-loose"), Dir: filepath.Join(a, "_epics", "0-loose")},
		{ID: "0-loose", Note: VaultEpic(v, "0-loose"), Dir: filepath.Join(b, "_epics", "0-loose"), Vault: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("EpicFolders = %+v\nwant %+v", got, want)
	}
}
