package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
	tfake "github.com/KeveenMenezes/baton/internal/tracker/fake"
)

// The PR round with a fake GitHub and an in-memory multiplexer: sync, the comments handed to the implementer once,
// the drafts posted only with a yes, the nudge after 24 working hours (copied, never posted), the description.
// Ported from the PR round cases of dotfiles task/tests (pr_sync, pr_comments, pr_drafts, pr_nudge_check).
func TestPRRound(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	ok(w.run("new", "-", "pr1", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "pr1")
	wt := filepath.Join(d, "api")
	rv := &tfake.Reviews{PRs: map[string]model.PR{wt: {Number: 7, URL: "https://github.com/me/api/pull/7", State: "OPEN", Me: "me",
		Comments: []model.Comment{
			{ID: "rPRR_1", Kind: "review", Author: "ana", Body: "Looks\noff", At: "2026-12-01T10:00:00Z"},
			{ID: "cIC_2", Kind: "comment", Author: "me", Body: "thanks", At: "2026-12-01T11:00:00Z"},
			{ID: "i55", Kind: "inline", Author: "bob", Body: "why?", Path: "a.go", Line: 12, At: "2026-12-02T09:00:00Z"},
		}}}}
	saved := lifeReviews
	t.Cleanup(func() { lifeReviews = saved })
	lifeReviews = func(*env) tracker.Reviews { return rv }
	var clipped []string
	life.Clip = func(s string) error { clipped = append(clipped, s); return nil }

	if _, out, errw := w.run("pr", "pr1", "sync"); !strings.Contains(out+errw, "PR state refreshed (3 comments)") {
		t.Errorf("sync: %s %s", out, errw)
	}
	if l := memory.FrontMatterList(read(t, filepath.Join(d, "TASK.md")), "prs"); len(l) != 1 || l[0] != "https://github.com/me/api/pull/7" {
		t.Errorf("front matter prs = %v", l)
	}
	_, out, _ := w.run("pr", "pr1", "comments")
	if !strings.Contains(out, "New review comments on the pull request of task pr1") ||
		!strings.Contains(out, "- [rPRR_1] ana on api#7: Looks off") || !strings.Contains(out, "- [i55] bob on api#7 a.go:12: why?") ||
		strings.Contains(out, "cIC_2") {
		t.Errorf("comments:\n%s", out)
	}
	m := &fake.Mux{}
	host.Mux = m
	name := agent.TaskName("pr1", "", model.RoleImplementer)
	if code, _, _ := w.run("pr", "pr1", "comments", "--send"); code == 0 {
		t.Error("sent without an implementer")
	}
	m.Agents = []mux.Agent{{Name: name, PaneID: "w1:p1", Status: "idle"}}
	ok(w.run("pr", "pr1", "comments", "--send"))
	if !m.Has("prompt "+name+" | New review comments") || strings.Join(store.PRSeen(d), " ") != "i55 rPRR_1" {
		t.Errorf("send: %v seen %v", m.Calls, store.PRSeen(d))
	}
	if _, out, _ := w.run("pr", "pr1", "comments"); !strings.Contains(out, "no new PR comments") {
		t.Errorf("comments again: %s", out)
	}

	drafts := filepath.Join(d, ".task", "drafts")
	if err := os.MkdirAll(drafts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(drafts, "reply-i55.md"), []byte("Because the API needs it."), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := w.run("pr", "pr1", "drafts"); !strings.Contains(out, "reply i55: Because the API needs it.") {
		t.Errorf("drafts: %s", out)
	}
	if code, _, _ := w.run("pr", "pr1", "drafts", "--post"); code == 0 || len(rv.Posted) != 0 {
		t.Errorf("posted without a yes: %v", rv.Posted)
	}
	ok(w.run("pr", "pr1", "drafts", "--post", "--yes"))
	if strings.Join(rv.Posted, "\n") != "reply "+wt+"#7 i55 Because the API needs it.\nreview "+wt+"#7 bob" {
		t.Errorf("posted: %q", rv.Posted)
	}
	p, found := store.ReadPosted(d)
	if !found || p.Repo != "api" || p.Number != 7 || strings.Join(p.Reviewers, ",") != "bob" {
		t.Errorf("pr-posted.json = %+v", p)
	}
	if sent, _ := filepath.Glob(filepath.Join(drafts, "sent", "*-reply-i55.md")); len(sent) != 1 {
		t.Errorf("draft not moved to sent: %v", sent)
	}

	// The nudge: not before 24 working hours, then drafted; the a key copies it, never posts it.
	at := time.Unix(p.At, 0)
	host.Now = func() time.Time { return at.Add(2 * time.Hour) }
	ok(w.run("__cycle-tick", "pr1"))
	if _, n := store.DraftFiles(d); n != nil {
		t.Error("nudge before 24 working hours")
	}
	host.Now = func() time.Time { return at.Add(8 * 24 * time.Hour) }
	ok(w.run("__cycle-tick", "pr1"))
	_, n := store.DraftFiles(d)
	if n == nil || !strings.Contains(n.Text, "Hi @bob, a gentle reminder: I answered your comments on api#7.") {
		t.Fatalf("nudge = %+v", n)
	}
	ok(w.run("pr", "pr1", "drafts", "--post", "--yes"))
	if len(clipped) != 1 || len(rv.Posted) != 2 {
		t.Errorf("nudge: clipped %v posted %v", clipped, rv.Posted)
	}

	// gh fails: the last good state stays, marked stale.
	rv.Fail = map[string]bool{wt: true}
	if _, out, errw := w.run("pr", "pr1", "sync"); !strings.Contains(out+errw, "3 comments, stale: gh failed") {
		t.Errorf("stale sync: %s %s", out, errw)
	}
}

func TestPRBody(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	ok(w.run("new", "-", "pb", "--repo", "api", "--no-open"))
	d := filepath.Join(w.root, "pb")
	note := filepath.Join(d, "TASK.md")
	md := strings.Replace(read(t, note), "## Context\n", "## Context\nWhy it matters.\n\n\n\nMore.\n", 1)
	md = strings.Replace(md, "---\n", "---\nticket: me/api#5\nupstream_title: Fix the thing\n", 1)
	if err := os.WriteFile(note, []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := w.run("pr-body", "pb")
	for _, want := range []string{"## Fix the thing\n\nCloses me/api#5\n\nWhy it matters.\n\nMore.\n\n## Change map", "```mermaid\nflowchart LR"} {
		if !strings.Contains(out, want) {
			t.Errorf("body misses %q:\n%s", want, out)
		}
	}
	rv := &tfake.Reviews{PRs: map[string]model.PR{filepath.Join(d, "api"): {Number: 9}}}
	saved := lifeReviews
	t.Cleanup(func() { lifeReviews = saved })
	lifeReviews = func(*env) tracker.Reviews { return rv }
	if code, _, _ := w.run("pr", "pb", "body", "--post"); code == 0 || len(rv.Posted) != 0 {
		t.Error("posted without a yes")
	}
	for _, a := range [][]string{{"--yes"}, {"--post", "--nope"}} { // a yes with nothing to post, and a typo, are errors
		if code, _, _ := w.run(append([]string{"pr", "pb", "body"}, a...)...); code == 0 || len(rv.Posted) != 0 {
			t.Errorf("%v: code %d, posted %v", a, code, rv.Posted)
		}
	}
	ok(w.run("pr", "pb", "body", "--post", "-y", "--dry-run"))
	if len(rv.Posted) != 0 {
		t.Error("--dry-run posted")
	}
	if ok(w.run("pr", "-y", "pb", "body", "--post")); len(rv.Posted) != 1 { // the yes before --post counts
		t.Errorf("-y first: %v", rv.Posted)
	}
	rv.Posted = nil
	if _, out, errw := w.run("pr", "pb", "body", "--post", "--yes"); len(rv.Posted) != 1 || !strings.Contains(out+errw, "PR description updated: api#9") {
		t.Errorf("post: %v %s %s", rv.Posted, out, errw)
	}
}
