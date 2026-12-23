package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	mfake "github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/watch"
)

// gateWorld is a task "job" with an api worktree, its effects run on an in-memory screen.
func gateWorld(t *testing.T, extra map[string]string) (w *lifeWorld, m *mfake.Mux, d string) {
	t.Helper()
	vars := map[string]string{"TASK_TRACKER": "0", "BATON_EFFECTS_ONLY": "", "BATON_EFFECTS": "", "TASK_NOTIFY": "0"}
	for k, v := range extra {
		vars[k] = v
	}
	w = newLifeWorld(t, vars)
	m = &mfake.Mux{}
	host.Mux = m
	must(t)(w.run("new", "-", "job", "--repo", "api", "--no-open"))
	return w, m, filepath.Join(w.root, "job")
}

func stageOf(t *testing.T, d string) (stage string, closed bool) {
	t.Helper()
	n := read(t, filepath.Join(d, "TASK.md"))
	return memory.TaskStage(n, ""), memory.FrontMatter(n, "closed") != ""
}

func settleNow(t *testing.T) []watch.Notice {
	t.Helper()
	e, err := newEnv(io.Discard, os.Stderr)
	must0(t, err)
	e.autoClose = true
	return e.settle(context.Background())
}

const mergedPR = `{"prs":[{"repo":"api","number":1,"state":"MERGED","merged":true,"comments":[]}],"fetched":1}`

func writePRs(t *testing.T, d, json string) {
	t.Helper()
	must0(t, os.MkdirAll(filepath.Join(d, ".task"), 0o755))
	must0(t, os.WriteFile(filepath.Join(d, ".task", "pr.json"), []byte(json), 0o644))
}

// Moving to done or discarded closes in the same step, or says what kept it open.
func TestDoneCloses(t *testing.T) {
	for _, c := range []struct {
		name     string
		stage    string
		env      map[string]string
		in       bool // the commits are in the default branch
		dirt     int
		working  bool
		tty      bool
		answer   bool
		yes      bool
		closed   bool
		asked    int
		wantText string
	}{
		{name: "merged", stage: "done", in: true, closed: true, wantText: "closed (the branches stay)"},
		{name: "discarded", stage: "discarded", in: true, closed: true, wantText: "closed (the branches stay)"},
		{name: "dirty", stage: "done", in: true, dirt: 2, tty: true, answer: true, wantText: "pending changes"},
		{name: "working agent", stage: "done", in: true, working: true, tty: true, answer: true, wantText: "an agent works"},
		{name: "unmerged, yes", stage: "done", tty: true, answer: true, asked: 1, closed: true, wantText: "closed (the branches stay)"},
		{name: "unmerged, no", stage: "done", tty: true, asked: 1, wantText: "not merged"},
		{name: "unmerged, --yes", stage: "done", tty: true, answer: true, yes: true, wantText: "not merged"},
		{name: "unmerged, no terminal", stage: "done", answer: true, wantText: "not merged"},
		{name: "an agent's command", stage: "done", in: true, env: map[string]string{"CLAUDE_CODE_SESSION_ID": "s"}, wantText: "an agent's command never closes"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, m, d := gateWorld(t, c.env)
			wt := filepath.Join(d, "api")
			setStage(t, d, "ship")
			writeState(t, d, `{"stage":"ship"}`)
			w.vcs.In = map[string]bool{wt: c.in}
			w.vcs.Dirt[wt] = c.dirt
			if c.working {
				md := filepath.Join(d, "TASK.md")
				must0(t, os.WriteFile(md, []byte(strings.Replace(read(t, md), "\n---\n", "\nsession_implementer: s-impl\n---\n", 1)), 0o644))
				m.Agents = []mux.Agent{{PaneID: "w1:p1", Name: "tjob-impl", Session: "s-impl", Status: "working"}}
			}
			asked := 0
			life.TTY = func() bool { return c.tty }
			host.Ask = func(q string, _ io.Writer) bool {
				if strings.Contains(q, "Not merged") {
					asked++
					return c.answer
				}
				return true // the unusual step (discarded from ship)
			}
			args := []string{"stage", "job", c.stage}
			if c.yes {
				args = append(args, "--yes")
			}
			out := must(t)(w.run(args...))
			stage, closed := stageOf(t, d)
			if stage != c.stage || closed != c.closed || asked != c.asked || store.Exists(wt) == c.closed || !strings.Contains(out, c.wantText) {
				t.Errorf("stage %s closed %v asked %d worktree %v\n%s", stage, closed, asked, store.Exists(wt), out)
			}
		})
	}
}

// watch: a ship whose pull requests are all merged is done and closed; one that cannot close waits and is retried.
func TestSettleMerged(t *testing.T) {
	w, _, d := gateWorld(t, nil)
	wt := filepath.Join(d, "api")
	setStage(t, d, "ship")
	writeState(t, d, `{"stage":"ship"}`)
	writePRs(t, d, `{"prs":[{"repo":"api","number":1,"state":"OPEN","comments":[]}],"fetched":1}`)
	if n := settleNow(t); len(n) != 0 {
		t.Fatalf("an open pull request: %v", n)
	}
	writePRs(t, d, mergedPR)
	w.tr.States = map[string]string{wt: "MERGED"}
	w.vcs.Dirt[wt] = 1
	n := settleNow(t)
	if s, closed := stageOf(t, d); s != "done" || closed || len(n) != 1 || n[0].Key != "close job" || !strings.Contains(n[0].Title, "done but not closed") {
		t.Fatalf("dirty: %s %v %v", s, closed, n)
	}
	w.vcs.Dirt[wt] = 0
	n = settleNow(t)
	if s, closed := stageOf(t, d); s != "done" || !closed || store.Exists(wt) || len(n) != 1 || n[0].Key != "" {
		t.Fatalf("clean again: %s %v %v", s, closed, n)
	}
	if n = settleNow(t); len(n) != 0 {
		t.Errorf("settled already: %v", n)
	}
}

// A done task from before the rule is only flagged by status, never closed by the watch.
func TestSettleLeavesOldDoneTasks(t *testing.T) {
	w, _, d := gateWorld(t, nil)
	writeState(t, d, `{"stage":"done"}`)
	setStage(t, d, "done")
	w.vcs.In = map[string]bool{filepath.Join(d, "api"): true}
	if n := settleNow(t); len(n) != 0 || !store.Exists(filepath.Join(d, "api")) {
		t.Errorf("closed an old task: %v", n)
	}
	if out := must(t)(w.run("status")); !strings.Contains(out, "done but not closed") {
		t.Errorf("status:\n%s", out)
	}
}

// watch runs the preflight of a held back tester again: still blocked is a keyed notice, passing starts the tester.
func TestSettleTester(t *testing.T) {
	w, m, d := gateWorld(t, nil)
	must(t)(w.run("open", "job", "--no-agent"))
	setStage(t, d, "check")
	writeState(t, d, `{"stage":"check","check_phase":"test","env_blocked":["tunnel down"]}`)
	host.Preflight = func(string) []string { return []string{"tunnel down"} }
	n := settleNow(t)
	if len(n) != 1 || n[0].Key != "tester job" || !strings.Contains(n[0].Title, "tester waits: tunnel down") {
		t.Fatalf("blocked: %v", n)
	}
	host.Preflight = func(string) []string { return nil }
	n = settleNow(t)
	if len(n) != 0 || !strings.Contains(strings.Join(m.Calls, "\n"), "Task job, test. Your part:") {
		t.Errorf("passing: %v\n%s", n, strings.Join(m.Calls, "\n"))
	}
}

func setStage(t *testing.T, d, stage string) {
	t.Helper()
	md := filepath.Join(d, "TASK.md")
	must0(t, os.WriteFile(md, []byte(strings.Replace(read(t, md), "stage: \"\"", "stage: "+stage, 1)), 0o644))
}

// open starts the build of a task with no stage; a review task keeps none; a closed one comes back whole.
func TestOpenStartsTheBuild(t *testing.T) {
	w, _, d := gateWorld(t, nil)
	ok := must(t)
	ok(w.run("open", "job"))
	if s, _ := stageOf(t, d); s != "build" || state(t, d)["stage"] != "build" {
		t.Fatalf("stage %q", s)
	}
	wt := filepath.Join(d, "api")
	w.vcs.In = map[string]bool{wt: true}
	host.Ask = func(string, io.Writer) bool { return true }
	out := ok(w.run("stage", "job", "done"))
	if _, closed := stageOf(t, d); !closed || store.Exists(wt) {
		t.Fatalf("not closed\n%s", out)
	}
	ok(w.run("open", "job"))
	if s, closed := stageOf(t, d); s != "build" || closed || !store.Exists(wt) {
		t.Errorf("reopened: %s closed %v worktree %v", s, closed, store.Exists(wt))
	}
	if out := ok(w.run("status")); !strings.Contains(out, "job") {
		t.Errorf("status hides the reopened task:\n%s", out)
	}
}

func TestOpenReviewKeepsNoStage(t *testing.T) {
	w, _, d := gateWorld(t, nil)
	md := filepath.Join(d, "TASK.md")
	must0(t, os.WriteFile(md, []byte(strings.Replace(read(t, md), "\n---\n", "\nsession_reviewer: s-rev\n---\n", 1)), 0o644))
	must(t)(w.run("open", "job"))
	if s, _ := stageOf(t, d); s != "" {
		t.Errorf("a review task went to %q", s)
	}
}

// During the check the implementer's `ready . check` starts a fresh review at once; anybody else's is no news.
func TestReadyCheckDuringCheck(t *testing.T) {
	for _, c := range []struct {
		session string
		fresh   bool
	}{{"s-impl", true}, {"s-rev", false}} {
		w, m, d := gateWorld(t, map[string]string{"CLAUDE_CODE_SESSION_ID": c.session})
		must(t)(w.run("open", "job", "--no-agent"))
		setStage(t, d, "check")
		md := filepath.Join(d, "TASK.md")
		must0(t, os.WriteFile(md, []byte(strings.Replace(read(t, md), "\n---\n", "\nsession_implementer: s-impl\nsession_reviewer: s-rev\n---\n", 1)), 0o644))
		writeState(t, d, `{"stage":"check","check_phase":"test","plan_approved":true}`)
		host.Ask = func(string, io.Writer) bool { t.Error("asked"); return false }
		_, _, _ = w.run("ready", "job", "check")
		if got := strings.Contains(strings.Join(m.Calls, "\n"), ", check. Your part: fresh review"); got != c.fresh {
			t.Errorf("%s: fresh review %v, want %v\n%s", c.session, got, c.fresh, strings.Join(m.Calls, "\n"))
		}
		if s := state(t, d); c.fresh && s["check_phase"] != "review" {
			t.Errorf("phase %v", s["check_phase"])
		}
	}
}

// A ticket closed upstream ends the task on the sync, and the watch's next settle closes it when it is clean.
func TestUpstreamClosedCloses(t *testing.T) {
	w, _, d := gateWorld(t, nil)
	wt := filepath.Join(d, "api")
	setStage(t, d, "ship")
	writeState(t, d, `{"stage":"ship"}`)
	w.vcs.In = map[string]bool{wt: true}
	w.vcs.Dirt[wt] = 1
	e, err := newEnv(io.Discard, io.Discard)
	must0(t, err)
	e.autoClose = true
	r, err := e.task("job")
	must0(t, err)
	e.markDoneIfFinished(r, "Active", "Closed")
	n := settleNow(t)
	if s, closed := stageOf(t, d); s != "done" || closed || len(n) != 1 || n[0].Key != "close job" {
		t.Fatalf("dirty: %s %v %v", s, closed, n)
	}
	w.vcs.Dirt[wt] = 0
	settleNow(t)
	if _, closed := stageOf(t, d); !closed || store.Exists(wt) {
		t.Error("clean: not closed")
	}
}
