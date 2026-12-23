package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	mfake "github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
	tfake "github.com/KeveenMenezes/baton/internal/tracker/fake"
	"github.com/KeveenMenezes/baton/internal/vcs"
	vfake "github.com/KeveenMenezes/baton/internal/vcs/fake"
)

// lifeWorld is the fixture's root with main clones (api, web) under <root>/../repos, the fakes for git and the
// trackers, no terminal, and the templates of testdata.
type lifeWorld struct {
	dir, root, repos string
	vcs              *vfake.VCS
	tr               *tfake.Tracker
	spawned          []string
	run              func(args ...string) (int, string, string)
}

func newLifeWorld(t *testing.T, extra map[string]string) *lifeWorld {
	t.Helper()
	repos := t.TempDir()
	vars := map[string]string{"BATON_REPOS": repos, "TASK_HOOK_DIR": "/hooks", "TASK_BOOTSTRAP": ""}
	for k, v := range extra {
		vars[k] = v
	}
	dir, run := fixture(t, vars)
	w := &lifeWorld{dir: dir, root: filepath.Dir(dir), repos: repos, run: run, tr: &tfake.Tracker{}}
	w.vcs = &vfake.VCS{Repos: map[string]*vfake.Repo{}, Dirt: map[string]int{},
		Mkdir: func(p string) { mkGit(t, p) },
		Mvdir: func(a, b string) { _ = os.MkdirAll(filepath.Dir(b), 0o755); _ = os.Rename(a, b) },
		Rmdir: func(p string) { _ = os.RemoveAll(p) }}
	for _, n := range []string{"api", "web"} {
		m := filepath.Join(repos, n)
		mkGit(t, m)
		w.vcs.Repos[m] = &vfake.Repo{Remote: map[string]bool{"main": true}}
	}
	sv, st, sl := lifeVCS, lifeTrackers, life
	t.Cleanup(func() { lifeVCS, lifeTrackers, life = sv, st, sl })
	lifeVCS = func(*env) vcs.VCS { return w.vcs }
	lifeTrackers = func(*env) (tracker.Issues, tracker.Boards) { return w.tr, w.tr }
	life = Life{TTY: func() bool { return false }, Line: func(string, io.Writer) (string, bool) { return "", false },
		Spawn: func(_ string, args ...string) error {
			w.spawned = append(w.spawned, strings.Join(args, " "))
			return nil
		}}
	host.Mux = &mfake.Mux{} // a screen that answers: nothing closes when it does not
	return w
}

func mkGit(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func outLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(l)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseRef(t *testing.T) {
	for _, c := range []struct {
		in   string
		want ref
		ok   bool
	}{
		{"me/tool#12", ref{"issue", "me/tool", "12"}, true},
		{"AB#4521", ref{"item", "", "4521"}, true},
		{"ab#7", ref{"item", "", "7"}, true},
		{"https://github.com/o/r/pull/9", ref{"pr", "o/r", "9"}, true},
		{"https://github.com/o/r/pull/9/files", ref{"pr", "o/r", "9"}, true},
		{"4521", ref{}, false},
		{"me/tool", ref{}, false},
		{"https://github.com/o/r/issues/9", ref{}, false},
	} {
		got, ok := parseRef(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseRef(%q) = %v %v, want %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// ticket_of and the slug cmd_review derives (dotfiles task/lib.sh, bin/task).
func TestTicketOfAndReviewSlug(t *testing.T) {
	for _, c := range []struct{ branch, ticket, slug string }{
		{"feature/4521/fix-login", "4521", "fix-login"},
		{"feature/4521-fix-login", "4521", "fix-login"},
		{"fix/12/x", "", "12-x"},
		{"main", "", "main"},
		{"feat/refactor-the-whole-thing-at-once-now", "", "refactor-the-whole-thing-at-on"},
	} {
		tk := ticketOf(c.branch)
		if tk != c.ticket {
			t.Errorf("ticketOf(%q) = %q, want %q", c.branch, tk, c.ticket)
		}
		if s := reviewSlug(c.branch, tk); s != c.slug {
			t.Errorf("reviewSlug(%q) = %q, want %q", c.branch, s, c.slug)
		}
	}
}

func TestTitleHelpers(t *testing.T) {
	if s, ti := splitTitle("[Pix] Cobrança automática"); s != "Pix" || ti != "Cobrança automática" {
		t.Errorf("splitTitle: %q %q", s, ti)
	}
	if s, ti := splitTitle("Plain title"); s != "Plain" || ti != "Plain title" {
		t.Errorf("splitTitle plain: %q %q", s, ti)
	}
	if s := shortSlug("A very long epic title that goes on and on"); len(s) > 28 || strings.HasSuffix(s, "-") {
		t.Errorf("shortSlug: %q", s)
	}
	for _, c := range []struct{ id, ticket, wt, slug string }{
		{"tool-12-fix-it", "me/tool#12", "12", "fix-it"},
		{"4521-fix-login", "4521", "4521", "fix-login"},
		{"just-a-slug", "", "", "just-a-slug"},
	} {
		if wt, slug := ticketSlug(c.id, c.ticket); wt != c.wt || slug != c.slug {
			t.Errorf("ticketSlug(%q, %q) = %q %q", c.id, c.ticket, wt, slug)
		}
	}
	for _, c := range []struct {
		work         bool
		id, tk, want string
	}{
		{false, "tool-12-x", "me/tool#12", "me/tool#12"},
		{true, "4521-x", "4521", "AB#4521"},
		{true, "4521-x", "", "AB#4521"},
		{false, "4521-x", "", ""},
		{true, "loose", "", ""},
	} {
		if got := ticketLine(c.work, c.id, c.tk); got != c.want {
			t.Errorf("ticketLine(%v, %q, %q) = %q, want %q", c.work, c.id, c.tk, got, c.want)
		}
	}
}

func TestParseNew(t *testing.T) {
	o, err := (&env{}).parseNew([]string{"4521", "fix", "--repo", "api", "--repo", "web", "--base", "dev", "--work", "--no-open"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(o.Repos, []string{"api", "web"}) || o.Base != "dev" || o.Space != "work" || !o.NoOpen ||
		!reflect.DeepEqual(o.pos, []string{"4521", "fix"}) {
		t.Errorf("parseNew: %+v", o)
	}
	for _, bad := range [][]string{{"--repo"}, {"--nope"}, {"a", "b", "c"}} {
		if _, err := (&env{}).parseNew(bad); err == nil {
			t.Errorf("parseNew(%v): no error", bad)
		}
	}
}

// new → add-repo → path → close: the note, the worktrees, the loose epic, the checks of close.
func TestNewAddRepoClose(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)

	out := ok(w.run("new", "-", "Fix login", "--repo", "api", "--no-open", "--title", `Fix "login"`))
	if !strings.Contains(out, "task ready: ") || !strings.Contains(out, "epic 0-loose") {
		t.Errorf("new: %s", out)
	}
	d := filepath.Join(w.root, "fix-login")
	note := read(t, filepath.Join(d, "TASK.md"))
	if memory.FrontMatter(note, "epic") != "0-loose" || !strings.Contains(note, "- `api` — feature//fix-login") &&
		!strings.Contains(note, "- `api` — ") {
		t.Errorf("note:\n%s", note)
	}
	if !strings.Contains(memory.FrontMatter(note, "title"), "Fix 'login'") {
		t.Errorf("title: %q", memory.FrontMatter(note, "title"))
	}
	if !store.IsRepo(filepath.Join(d, "api")) || !store.Exists(filepath.Join(d, "CLAUDE.md")) ||
		!store.Exists(filepath.Join(d, ".claude", "settings.json")) {
		t.Errorf("task folder incomplete: %v", store.Repos(d))
	}
	if s := read(t, filepath.Join(d, ".claude", "settings.json")); !strings.Contains(s, " hook session-start") {
		t.Errorf("settings without the hooks:\n%s", s)
	}
	if !store.Exists(filepath.Join(w.root, "_epics", "0-loose")) {
		t.Errorf("no loose epic")
	}
	if len(w.spawned) != 0 {
		t.Errorf("TASK_TRACKER=0 spawned %v", w.spawned)
	}

	ok(w.run("add-repo", "fix-login", "web", "--base", "dev"))
	if got := w.vcs.Trees(); !strings.Contains(got, "web "+filepath.Join(d, "web")) {
		t.Errorf("trees:\n%s", got)
	}
	if code, _, _ := w.run("add-repo", "fix-login", "web"); code == 0 {
		t.Errorf("add-repo twice: no error")
	}

	if out := ok(w.run("path", "fix-login")); strings.TrimSpace(out) != d {
		t.Errorf("path: %q", out)
	}

	// no terminal: cancelled; changes: refused; then closed with --yes
	if code, _, errw := w.run("close", "fix-login"); code == 0 || !strings.Contains(errw, "cancelled") {
		t.Errorf("close without a terminal: %d %s", code, errw)
	}
	w.vcs.Dirt[filepath.Join(d, "api")] = 2
	if code, out, errw := w.run("close", "fix-login", "--yes"); code == 0 || !strings.Contains(errw, "pending changes") ||
		!strings.Contains(out, "no(2)") {
		t.Errorf("close of a dirty task: %d %s %s", code, out, errw)
	}
	w.vcs.Dirt = map[string]int{}
	w.tr.States = map[string]string{filepath.Join(d, "api"): "MERGED"}
	out = ok(w.run("close", "fix-login", "--yes"))
	if !strings.Contains(out, "1 branch(es) not merged") || !strings.Contains(out, "yes (MERGED)") ||
		!strings.Contains(out, "task closed: fix-login") {
		t.Errorf("close:\n%s", out)
	}
	if store.Exists(filepath.Join(d, "api")) || store.Exists(filepath.Join(d, "web")) {
		t.Errorf("worktrees left: %v", store.Repos(d))
	}
	note = read(t, filepath.Join(d, "TASK.md"))
	if memory.TaskStage(note, "") != "done" || memory.FrontMatter(note, "closed") != "2026-12-13" ||
		!strings.Contains(note, "task closed") || !strings.Contains(memory.FrontMatter(note, "repos"), "web") {
		t.Errorf("closed note:\n%s", note)
	}
}

// Closing asks only when a branch is not merged; with everything merged it goes on without a question.
func TestCloseAsksOnlyUnmerged(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	for _, n := range []string{"merged", "open"} {
		ok(w.run("new", "-", n, "--repo", "api", "--no-open"))
	}
	w.tr.States = map[string]string{filepath.Join(w.root, "merged", "api"): "MERGED"}
	asked := 0
	host.Ask = func(string, io.Writer) bool { asked++; return false }
	if out := ok(w.run("close", "merged")); asked != 0 || !strings.Contains(out, "task closed: merged") {
		t.Errorf("merged: asked %d times\n%s", asked, out)
	}
	if code, _, errw := w.run("close", "open"); code == 0 || asked != 1 || !strings.Contains(errw, "cancelled (") ||
		!store.Exists(filepath.Join(w.root, "open", "api")) {
		t.Errorf("unmerged: %d, asked %d times, %s", code, asked, errw)
	}
}

func TestCloseKeepsDiscardedAndFailures(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	ok(w.run("new", "-", "gone", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "gone")
	ok(w.run("stage", "gone", "discarded"))
	w.vcs.Repos[filepath.Join(w.repos, "api")].FailRm = true
	if code, _, errw := w.run("close", "gone", "--yes"); code == 0 || !strings.Contains(errw, "the task stays open") {
		t.Errorf("failed removal: %d %s", code, errw)
	}
	w.vcs.Repos[filepath.Join(w.repos, "api")].FailRm = false
	ok(w.run("close", "gone", "--yes"))
	if s := memory.TaskStage(read(t, filepath.Join(d, "TASK.md")), ""); s != "discarded" {
		t.Errorf("discarded became %q", s)
	}
}

// mux none: close reads the agents' registry as park does, and refuses while one of the task's agents works
// (review f7).
func TestCloseWithoutScreenRefusesAWorkingAgent(t *testing.T) {
	state := t.TempDir()
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0", "BATON_MUX": "none", "BATON_STATE_DIR": state})
	host.Mux = nil // the one BATON_MUX names
	ok := must(t)
	ok(w.run("new", "-", "busy", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "busy")
	md := filepath.Join(d, "TASK.md")
	must0(t, os.WriteFile(md, []byte(strings.Replace(read(t, md), "\n---\n", "\nsession_implementer: s-impl\n---\n", 1)), 0o644))
	ok(w.run("stage", "busy", "discarded"))
	reg := agentstate.Dir(host.Getenv)
	must0(t, os.MkdirAll(reg, 0o755))
	entry := func(status string) {
		b, err := json.Marshal(agentstate.Entry{Session: "s-impl", Status: status, Cwd: d, Event: "UserPromptSubmit", Updated: time.Now()})
		must0(t, err)
		must0(t, os.WriteFile(filepath.Join(reg, "s-impl.json"), b, 0o600))
	}
	entry("working")
	if code, _, errw := w.run("close", "busy", "--yes"); code == 0 || !strings.Contains(errw, "implementer is working") {
		t.Fatalf("close under a working agent: %d %s", code, errw)
	}
	if !store.IsRepo(filepath.Join(d, "api")) {
		t.Fatal("worktree removed under a working agent")
	}
	entry("idle")
	ok(w.run("close", "busy", "--yes"))
	if store.IsRepo(filepath.Join(d, "api")) {
		t.Error("idle agent: worktree not removed")
	}
}

func TestTicketsAndCapture(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"BATON_SPACES": "work"})
	ok := must(t)
	for id, tk := range map[string]string{"tool-5-x": "me/tool#5", "4521-fix": "", "9-old": "9"} {
		md := "---\nticket: " + tk + "\nstatus: active\n---\n# " + id + "\n\n## Log\n"
		if id == "9-old" {
			md = strings.Replace(md, "active", "closed", 1)
		}
		if err := os.MkdirAll(filepath.Join(w.root, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.root, id, "TASK.md"), []byte(md), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Fields(ok(w.run("tickets")))
	want := []string{"AB#4521", "me/tool#5"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tickets = %v, want %v", got, want)
	}

	out := ok(w.run("capture", "look", "at", "this"))
	if !strings.Contains(out, "noted in the log") || !strings.Contains(taskNote(t, w.dir), "look at this") {
		t.Errorf("capture in a task: %s", out)
	}
	outside := filepath.Join(filepath.Dir(w.root), "elsewhere")
	w2 := newLifeWorld(t, map[string]string{"HERDR_ACTIVE_PANE_CWD": outside, "BATON_INBOXES": filepath.Join(t.TempDir(), "Inbox.md")})
	out = must(t)(w2.run("capture", "buy", "milk"))
	if !strings.Contains(out, "noted in ") {
		t.Errorf("capture outside: %s", out)
	}
}

func TestEpicNewListClose(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	id := outLine(ok(w.run("epic", "new", "--local", "Billing revamp")))
	if !strings.HasPrefix(id, "261213-billing-revamp") {
		t.Fatalf("epic id %q", id)
	}
	if out := ok(w.run("epic", "list")); !strings.Contains(out, id) {
		t.Errorf("epic list: %s", out)
	}
	ok(w.run("new", "-", "part", "--repo", "api", "--no-open", "--epic", id))
	if code, _, errw := w.run("epic", "close", id); code == 0 || !strings.Contains(errw, "part") {
		t.Errorf("epic close with an open task: %d %s", code, errw)
	}
	ok(w.run("close", "part", "--yes"))
	out := ok(w.run("epic", "close", id))
	if !strings.Contains(out, "archived") || !store.Exists(filepath.Join(w.root, "_epics", "_archive", id)) ||
		store.Exists(filepath.Join(w.root, "_epics", id)) {
		t.Errorf("epic close: %s", out)
	}
}

func TestEpicNewGitHubAndSync(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"BATON_SPACES": "personal", "TASK_TRACKER": "0"})
	ok := must(t)
	w.tr.Next = 40
	id := outLine(ok(w.run("epic", "new", "--github", "me/tool", "New CLI")))
	if !strings.HasPrefix(id, "gh-tool-") || !strings.HasSuffix(id, "-new-cli") {
		t.Fatalf("epic id %q (created %v)", id, w.tr.Created)
	}
	out := ok(w.run("new", "-", "first piece", "--repo", "api", "--no-open", "--epic", id))
	if len(w.tr.Created) != 2 || len(w.tr.Linked) != 1 {
		t.Errorf("sub-issue: created %v linked %v (%s)", w.tr.Created, w.tr.Linked, out)
	}
	n := read(t, filepath.Join(w.root, "_epics", id, "EPIC.md"))
	ref := memory.FrontMatter(n, "ref")
	var task string
	ents, _ := os.ReadDir(w.root)
	for _, e := range ents {
		if strings.Contains(e.Name(), "first-piece") {
			task = e.Name()
		}
	}
	tk := memory.FrontMatter(read(t, filepath.Join(w.root, task, "TASK.md")), "ticket")
	w.tr.Subs = map[string][]tracker.Sub{ref: {{Ref: tk, State: "closed", Labels: "bug", Assignees: "me"}}}
	out = ok(w.run("epic", "sync", task))
	note := read(t, filepath.Join(w.root, task, "TASK.md"))
	if memory.FrontMatter(note, "upstream_state") != "closed" || memory.TaskStage(note, "") != "done" {
		t.Errorf("epic sync:\n%s\n%s", out, note)
	}
}

func TestMove(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"BATON_SPACES": "personal", "TASK_TRACKER": "0"})
	ok := must(t)
	a := outLine(ok(w.run("epic", "new", "--github", "me/tool", "First")))
	b := outLine(ok(w.run("epic", "new", "--github", "me/tool", "Second")))
	ok(w.run("new", "-", "piece", "--repo", "api", "--no-open", "--epic", a))
	ents, _ := os.ReadDir(w.root)
	var task string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), "-piece") {
			task = e.Name()
		}
	}
	out := ok(w.run("move", task, b))
	if !strings.Contains(out, "GitHub link unchanged") || !strings.Contains(out, "moved: "+a+" → "+b) {
		t.Errorf("move:\n%s", out)
	}
	if ep := memory.FrontMatter(read(t, filepath.Join(w.root, task, "TASK.md")), "epic"); ep != b {
		t.Errorf("epic after move: %q", ep)
	}
	if out := ok(w.run("move", task, b)); !strings.Contains(out, "already in") {
		t.Errorf("move twice: %s", out)
	}
	ok(w.run("move", task, a, "--relink", "--yes"))
	if last := w.tr.Linked[len(w.tr.Linked)-1]; !strings.Contains(last, "#") {
		t.Errorf("relink: linked %v calls %v", w.tr.Linked, w.tr.Calls)
	}
	found := false
	for _, c := range w.tr.Calls {
		found = found || strings.HasPrefix(c, "move-sub ")
	}
	if !found {
		t.Errorf("no move-sub call: %v", w.tr.Calls)
	}
}

// relink: dry run changes nothing; --rename --yes moves the worktrees, the rest of the folder (a symlink stays),
// the transcripts (task folder and worktree, never one that only shares the prefix) of every folder claude_dirs
// names, not only ~/.claude and CLAUDE_CONFIG_DIR (review f5).
func TestRelink(t *testing.T) {
	claude, other := t.TempDir(), t.TempDir()
	cfg := filepath.Join(t.TempDir(), "config.toml")
	must0(t, os.WriteFile(cfg, []byte(fmt.Sprintf("claude_dirs = [%q, %q]\n", other, claude)), 0o644))
	w := newLifeWorld(t, map[string]string{"BATON_SPACES": "personal", "TASK_TRACKER": "0", "BATON_CONFIG": cfg,
		"HOME": t.TempDir()})
	ok := must(t)
	ok(w.run("new", "-", "fix thing", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "fix-thing")
	enc := store.ClaudeProject(d)
	for _, p := range []string{enc, enc + "-api", enc + "x"} {
		if err := os.MkdirAll(filepath.Join(claude, "projects", p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.tr.Issues = map[string]tracker.Issue{"me/tool#5": {Ref: "me/tool#5", Title: `Fix "the" thing`, State: "open"}}
	if code, _, errw := w.run("relink", "fix-thing", "nope"); code == 0 || !strings.Contains(errw, "ticket:") {
		t.Errorf("bad ticket: %d %s", code, errw)
	}
	out := ok(w.run("relink", "fix-thing", "me/tool#5", "--rename"))
	if !strings.Contains(out, "dry run") || !strings.Contains(out, "fix-thing → tool-5-fix-thing") ||
		strings.Count(out, "transcripts:") != 2 || memory.FrontMatter(read(t, filepath.Join(d, "TASK.md")), "ticket") != "" {
		t.Errorf("dry run:\n%s", out)
	}
	// on a terminal it shows the steps and asks there: a no changes nothing
	asked := 0
	life.TTY = func() bool { return true }
	host.Ask = func(string, io.Writer) bool { asked++; return false }
	if out := ok(w.run("relink", "fix-thing", "me/tool#5", "--rename")); asked != 1 || !strings.Contains(out, "front matter: ticket me/tool#5") ||
		memory.FrontMatter(read(t, filepath.Join(d, "TASK.md")), "ticket") != "" {
		t.Errorf("asked %d times:\n%s", asked, out)
	}
	// --dry-run never asks
	ok(w.run("relink", "fix-thing", "me/tool#5", "-n"))
	if asked != 1 {
		t.Error("--dry-run asked")
	}
	host.Ask = func(string, io.Writer) bool { return true }
	ok(w.run("relink", "fix-thing", "--rename", "me/tool#5"))
	nd := filepath.Join(w.root, "tool-5-fix-thing")
	note := read(t, filepath.Join(nd, "TASK.md"))
	if memory.FrontMatter(note, "ticket") != "me/tool#5" || memory.FrontMatter(note, "upstream_state") != "open" ||
		!strings.Contains(note, "# tool-5-fix-thing\n") || !strings.Contains(note, "renamed from fix-thing") {
		t.Errorf("note after relink:\n%s", note)
	}
	if !store.IsLink(d) || !store.IsRepo(filepath.Join(nd, "api")) {
		t.Errorf("folders: link %v, api %v", store.IsLink(d), store.Repos(nd))
	}
	nenc := store.ClaudeProject(nd)
	for _, p := range []string{nenc, nenc + "-api"} {
		if !store.Exists(filepath.Join(claude, "projects", p)) {
			t.Errorf("transcripts not moved: %s", p)
		}
	}
	if !store.IsLink(filepath.Join(claude, "projects", enc)) || store.IsLink(filepath.Join(claude, "projects", enc+"x")) {
		t.Errorf("transcript links wrong")
	}
}

// new renders its files from the embedded templates under ~/.config/baton/templates/ (an override wins, a .local.md
// is appended), and writes the same settings.json doctor hooks does (review f2).
func TestNewUsesEmbeddedTemplates(t *testing.T) {
	xdg := t.TempDir()
	tpl := filepath.Join(xdg, "baton", "templates")
	must0(t, os.MkdirAll(tpl, 0o755))
	must0(t, os.WriteFile(filepath.Join(tpl, "CLAUDE-task.local.md"), []byte("Mine: run make lint.\n"), 0o644))
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0", "XDG_CONFIG_HOME": xdg})
	must(t)(w.run("new", "-", "tpl", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "tpl")
	if c := read(t, filepath.Join(d, "CLAUDE.md")); !strings.Contains(c, "# Task tpl") || !strings.Contains(c, "Mine: run make lint.") {
		t.Errorf("CLAUDE.md:\n%s", c)
	}
	want := settingsOf(t)
	if got := read(t, store.SettingsFile(d)); got != string(want) {
		t.Errorf("settings.json differs from doctor hooks':\n%s\n---\n%s", got, want)
	}
	if code, out, errw := w.run("doctor", "hooks"); code != 0 || strings.Contains(out+errw, "tpl") {
		t.Errorf("doctor hooks after new: %d %s %s", code, out, errw)
	}
}

// Two spaces share the 0-loose epic: --personal --epic 0-loose makes the task in the personal space (it took the
// work one's, the first space with that id), and an epic outside the space asked for is refused.
func TestNewEpicOfTheSpaceAsked(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0", "BATON_SPACES": "work:personal"})
	root2 := t.TempDir()
	get := host.Getenv
	host.Getenv = func(k string) string {
		switch k {
		case "BATON_ROOTS":
			return w.root + ":" + root2
		case "BATON_REPOS":
			return w.repos + ":" + w.repos
		}
		return get(k)
	}
	ok := must(t)
	block := "---\nshort: Loose\ntitle: Tasks without an epic\n---\n# 0-loose\n\n## Tasks\n" + memory.TasksStart + "\n" +
		memory.TasksEnd + "\n"
	for _, r := range []string{w.root, root2} {
		if err := os.MkdirAll(filepath.Join(r, "_epics", "0-loose"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r, "_epics", "0-loose", "EPIC.md"), []byte(block), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// from a work folder: the task, and its epic, are the personal space's (both spaces have a 0-loose)
	ok(w.run("new", "-", "mine", "--repo", "api", "--personal", "--epic", "0-loose", "--no-open"))
	if !store.Exists(filepath.Join(root2, "mine", "TASK.md")) || store.Exists(filepath.Join(w.root, "mine")) {
		t.Errorf("the task is not in the personal space: %v", store.Repos(filepath.Join(w.root, "mine")))
	}
	pnote, _ := os.ReadFile(filepath.Join(root2, "_epics", "0-loose", "EPIC.md"))
	wnote, _ := os.ReadFile(filepath.Join(w.root, "_epics", "0-loose", "EPIC.md"))
	if !strings.Contains(string(pnote), "mine") || strings.Contains(string(wnote), "mine") {
		t.Errorf("the epic block refreshed is not the personal 0-loose's:\npersonal %s\nwork %s", pnote, wnote)
	}
	// on screen (the hub, watch, open from a work folder) the personal task's epic is the personal 0-loose
	e, err := newEnv(io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.task("mine")
	if err != nil {
		t.Fatal(err)
	}
	ep := e.screenTask(r).Epic
	if want := filepath.Join(root2, "_epics", "0-loose"); ep.Dir != want {
		t.Errorf("epic on screen = %q, want %q", ep.Dir, want)
	}
	if cards := (desk{e}).Tasks(ep); len(cards) != 1 || cards[0].ID != "mine" {
		t.Errorf("the personal 0-loose's tasks = %v", cards)
	}
	if n := len(e.allEpics()); n != 2 {
		t.Errorf("every epic of every space: %d, want both 0-loose", n)
	}
	// the two 0-loose are made alike: on screen (found by its names) the later space's has its own
	if ep.Short != "Loose (personal)" || ep.Label != "Loose (personal) · Tasks without an epic" {
		t.Errorf("personal 0-loose on screen = %q / %q", ep.Short, ep.Label)
	}
	work := e.epicIn(0, "0-loose")
	if work.Short != "Loose" || work.Label != "Loose · Tasks without an epic" {
		t.Errorf("work 0-loose on screen = %q / %q", work.Short, work.Label)
	}
	snap := mux.Snapshot{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "Loose"}}}
	if _, ok := board.EpicWorkspace(snap, ep.Label, ep.Short); ok {
		t.Error("the personal 0-loose found the work one's workspace")
	}
	if _, ok := board.EpicWorkspace(snap, work.Label, work.Short); !ok {
		t.Error("the work 0-loose lost its workspace")
	}
	for _, h := range e.hubEpics(snap) {
		if h.ID == "0-loose" && h.Workspace != (h.Label == work.Label) {
			t.Errorf("hub: %s workspace=%v", h.Label, h.Workspace)
		}
	}
	// with no space asked, the folder's space (the fixture's cwd is in the work root)
	ok(w.run("new", "-", "here", "--repo", "api", "--epic", "0-loose", "--no-open"))
	if !store.Exists(filepath.Join(w.root, "here", "TASK.md")) {
		t.Error("the task is not in the folder's space")
	}
	if err := os.MkdirAll(filepath.Join(root2, "_epics", "solo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "_epics", "solo", "EPIC.md"), []byte("# solo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := w.run("new", "-", "nope", "--repo", "api", "--work", "--epic", "solo", "--no-open"); code == 0 ||
		!strings.Contains(errw, "epic solo is not in the work space") {
		t.Errorf("--work with a personal epic: %d %s", code, errw)
	}
	// run from a personal task's folder, the personal 0-loose wins with no flag
	wd := host.Getwd
	defer func() { host.Getwd = wd }()
	host.Getwd = func() (string, error) { return filepath.Join(root2, "mine"), nil }
	ok(w.run("new", "-", "there", "--repo", "api", "--epic", "0-loose", "--no-open"))
	if !store.Exists(filepath.Join(root2, "there", "TASK.md")) {
		t.Error("the task is not in the space of the folder it was made from")
	}
}
