package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The whole cycle, build → check → ship, with the role agents on: the user's gates by hand (approve, the ship), the
// agents' part done by the fake claude (testdata/fakeclaude) from its briefings. Ported from the cycle cases of
// e2e.sh (the cycle panel and the role tabs on herdr) to mux none and tmux, which need no herdr.

// stageState is what `task stage <id> --json` says.
type stageState struct {
	Stage string `json:"stage"`
	Ready *struct {
		Next string `json:"next"`
		Kind string `json:"kind"`
	} `json:"ready"`
	Rounds       int    `json:"rounds"`
	PlanApproved bool   `json:"plan_approved"`
	CheckPhase   string `json:"check_phase"`
}

func (w *world) stage(dir string, env map[string]string) stageState {
	w.t.Helper()
	r := w.baton(dir, env, "stage", "t1", "--json")
	var s stageState
	if r.Code != 0 || json.Unmarshal([]byte(r.Out), &s) != nil {
		w.t.Fatalf("stage --json: %d %q %q", r.Code, r.Out, r.Err)
	}
	return s
}

// ok runs a command that must succeed and returns its result.
func (w *world) ok(dir string, env map[string]string, args ...string) result {
	w.t.Helper()
	r := w.baton(dir, env, args...)
	if r.Code != 0 {
		w.t.Fatalf("task %s: exit %d\n%s%s", strings.Join(args, " "), r.Code, r.Out, r.Err)
	}
	return r
}

func (w *world) claudeLog() string {
	b, _ := os.ReadFile(w.env["FAKE_CLAUDE_LOG"])
	return string(b)
}

// a task to run the cycle on: t1 of the fixture, with a git repository.
func cycleTask(w *world) string {
	dir := filepath.Join(w.Root, "t1")
	w.copyFixture("t1", dir)
	w.gitRepo(filepath.Join(dir, "repo"), "feature/t1")
	return dir
}

var startRx = regexp.MustCompile(`(?m)^# start (\S+) in a terminal:\n(.+)\n# paste into (\S+):\n(.+)$`)

// TestCycleNone: with mux none baton prints, on stderr, the command that starts each role and its briefing; the
// test is the user, who runs the command and pastes the briefing. Each printed command must start the agent as
// printed (the fake claude stands for claude on PATH).
func TestCycleNone(t *testing.T) {
	w := newWorld(t)
	dir := cycleTask(w)
	env := map[string]string{"BATON_MUX": "none", "TASK_CYCLE_ROLES": "1", "FAKE_CLAUDE_ACT": "1"}

	// run the agents baton asked for, each with its briefing
	agents := func(r result) []string {
		t.Helper()
		var names []string
		for _, m := range startRx.FindAllStringSubmatch(r.Err, -1) {
			if m[1] != m[3] {
				t.Fatalf("started %s, briefed %s", m[1], m[3])
			}
			names = append(names, m[1])
			c := exec.Command("sh", "-c", m[2])
			c.Env = w.environ(env)
			c.Stdin = strings.NewReader(m[4] + "\n")
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", m[2], err, out)
			}
		}
		return names
	}

	steps := []struct {
		args   []string // the user's command
		agents []string // the agents it starts, in order (each then does its part)
		want   func(s stageState) bool
	}{
		{[]string{"stage", ".", "build"}, []string{"t-impl"},
			func(s stageState) bool { return s.Stage == "build" && s.Ready != nil && s.Ready.Kind == "plan" }},
		// the plan is approved: the implementer builds and hands over to the reviewer, who hands over to the tester,
		// who hands the ship to the user
		{[]string{"approve", "."}, []string{"t-impl"},
			func(s stageState) bool { return s.Stage == "check" && s.CheckPhase == "review" }},
	}
	for _, st := range steps {
		r := w.ok(dir, env, st.args...)
		if got := agents(r); strings.Join(got, " ") != strings.Join(st.agents, " ") {
			t.Fatalf("task %s started %v, want %v\n%s", strings.Join(st.args, " "), got, st.agents, r.Err)
		}
		if s := w.stage(dir, env); !st.want(s) {
			t.Fatalf("after task %s: %+v\n%s", strings.Join(st.args, " "), s, w.claudeLog())
		}
	}
	// the implementer's `ready . check` started the reviewer: its output went to the agent; run the chain by hand
	// from here, as the user of mux none would, reading what each ready printed
	for _, who := range []string{"t-rev", "t-test"} {
		r := w.baton(dir, env, "__briefing", "t1", map[string]string{"t-rev": "check", "t-test": "test"}[who])
		c := exec.Command(fakeClaude, "--session-id", who+"-s")
		c.Dir, c.Env = dir, w.environ(map[string]string{"BATON_MUX": "none", "TASK_CYCLE_ROLES": "1", "FAKE_CLAUDE_ACT": "1", "BATON_AGENT": who})
		c.Stdin = strings.NewReader(r.Out + "\n")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", who, err, out)
		}
	}
	s := w.stage(dir, env)
	if s.Stage != "check" || s.Ready == nil || s.Ready.Next != "ship" {
		t.Fatalf("after the tester: %+v\n%s", s, w.claudeLog())
	}
	w.ok(dir, env, "stage", ".", "ship")
	if s := w.stage(dir, env); s.Stage != "ship" {
		t.Fatalf("after the ship: %+v", s)
	}
	acc := w.ok(dir, env, "accept", ".", "list", "--json").Out
	if !strings.Contains(acc, `"passes": true`) && !strings.Contains(acc, `"passes":true`) {
		t.Fatalf("the tester's pass is not recorded: %s", acc)
	}
	log := w.claudeLog()
	for _, want := range []string{"t-impl: Task t1, build.", "t-impl: Task t1, plan-approved.", "t-rev: Task t1, check.",
		"t-test: Task t1, test.", "$ baton ready . ship --note evidence → <nil>"} {
		if !strings.Contains(log, want) {
			t.Errorf("the agents' log lacks %q:\n%s", want, log)
		}
	}
}

// TestCycleTmux: the cycle on a tmux server of its own (-L, no config; BATON_E2E_TMUX=1, set by the CI): baton
// starts each role in its own window of the task's session, types its start script, waits for its SessionStart hook
// and pastes the briefing; the fake claude does each role's part, so after the plan's approval the cycle runs by
// itself up to the ship.
func TestCycleTmux(t *testing.T) {
	if os.Getenv("BATON_E2E_TMUX") != "1" {
		t.Skip("BATON_E2E_TMUX=1 runs it (a tmux server of its own)")
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal("BATON_E2E_TMUX=1 but tmux is not installed")
	}
	w := newWorld(t)
	// the code is a worktree of a main clone with an origin, as `new` makes it, so that the end can remove it
	dir := filepath.Join(w.Root, "t1")
	w.copyFixture("t1", dir)
	origin, clone, wt := filepath.Join(w.T, "origin.git"), filepath.Join(w.T, "projects", "repo"), filepath.Join(dir, "repo")
	w.gitRepo(clone, "main")
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Env = w.environ(nil)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "--bare", "-b", "main", origin)
	git("-C", clone, "remote", "add", "origin", origin)
	git("-C", clone, "push", "-q", "-u", "origin", "main")
	git("-C", clone, "worktree", "add", "-q", "-b", "feature/t1", wt)
	w.script("gh", "#!/bin/sh\nexit 1\n")                                      // no network: the pull request's state is the file below
	sock := fmt.Sprintf("baton-e2e-%d-%d", os.Getpid(), time.Now().UnixNano()) // one per run (go test -count)
	env := map[string]string{"BATON_MUX": "tmux", "BATON_TMUX_SOCKET": sock, "TASK_CYCLE_ROLES": "1", "FAKE_CLAUDE_ACT": "1"}
	tm := func(args ...string) string {
		t.Helper()
		c := exec.Command(bin, append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		c.Env = w.environ(env)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// a plain sh, not a login shell: a login shell reads /etc/profile, which on Debian resets PATH (no fake claude)
	tm("new-session", "-d", "-s", "t1", "-x", "200", "-y", "50", "-c", dir, "/bin/sh", ";",
		"set-option", "-g", "default-command", "/bin/sh")
	t.Cleanup(func() { stopTmux(bin, sock, w.environ(env)) })
	tm("set-option", "-t", "t1", "@baton_label", "t1")

	wait := func(what string, ok func(s stageState) bool) {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
			s := w.stage(dir, env)
			if ok(s) {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waiting for %s: %+v\nagents:\n%s\npanes:\n%s\nscreen:\n%s", what, s, w.claudeLog(),
					tm("list-panes", "-a", "-F", "#{window_name} #{pane_id} #{pane_current_command} #{@baton_agent}"),
					tm("capture-pane", "-p", "-t", "t1"))
			}
		}
	}
	w.ok(dir, env, "open", "t1", "--no-focus") // no stage: it goes to build by itself
	wait("the plan", func(s stageState) bool { return s.Ready != nil && s.Ready.Kind == "plan" })
	w.ok(dir, env, "approve", ".")
	wait("the ship", func(s stageState) bool { return s.Stage == "check" && s.Ready != nil && s.Ready.Next == "ship" })
	w.ok(dir, env, "stage", ".", "ship")

	// each role ran in a pane of the session, the reviewer and the tester parked (their panes closed) when done
	log := w.claudeLog()
	for _, want := range []string{"t-impl start", "t-impl: Task t1, build.", "t-impl: Task t1, plan-approved.",
		"t-rev start", "t-rev: Task t1, check.", "t-test start", "t-test: Task t1, test."} {
		if !strings.Contains(log, want) {
			t.Errorf("the agents' log lacks %q:\n%s", want, log)
		}
	}
	if panes := tm("list-panes", "-s", "-t", "t1", "-F", "#{@baton_agent}"); strings.Contains(panes, "t-rev") ||
		!strings.Contains(panes, "t-impl") {
		t.Errorf("the session's panes: %q (the implementer stays, the checkers park)", panes)
	}
	// the ship's briefing has just reached the implementer: it is working until its Stop hook comes
	list := ""
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if list = w.ok(dir, env, "list", "--json").Out; strings.Contains(list, `"implementer": "idle"`) ||
			time.Now().After(end) {
			break
		}
	}
	if !strings.Contains(list, `"implementer": "idle"`) {
		t.Errorf("list does not show the implementer idle (the registry the hooks fill): %s", list)
	}

	// visual sync --names: the session's old label back to the standard one, the stage token reported
	tm("set-option", "-t", "t1", "@baton_label", "t1 · ship")
	env["TASK_VISUAL"] = "1" // the world turns the tokens off
	w.ok(dir, env, "visual", "sync", "--names")
	if l := tm("show-options", "-v", "-t", "t1", "@baton_label"); l != "t1" {
		t.Errorf("visual sync --names left the label %q", l)
	}
	if o := tm("show-options", "-t", "t1"); !strings.Contains(o, "stage ship") {
		t.Errorf("visual sync reported no stage token:\n%s", o)
	}

	// the pull request is merged: a tick of the watch moves the task to done and closes it, nobody asked
	pr := `{"prs":[{"repo":"repo","number":1,"state":"MERGED","merged":true,"comments":[]}],"fetched":4102444800}`
	must(t, os.WriteFile(filepath.Join(dir, ".task", "pr.json"), []byte(pr), 0o644))
	r := w.ok(w.T, env, "watch", "--once")
	if s := w.stage(w.T, env); s.Stage != "done" {
		t.Fatalf("after the merge: %+v\n%s%s", s, r.Out, r.Err)
	}
	note, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if _, err := os.Stat(wt); err == nil || !strings.Contains(string(note), "\nclosed: ") {
		t.Errorf("not closed: worktree %v\n%s%s\n%s", err, r.Out, r.Err, note)
	}
	if b := git("-C", clone, "branch", "--list", "feature/t1"); b == "" {
		t.Error("the close removed the branch")
	}
}

// stopTmux ends the test's tmux server once its agents are gone. A fake claude whose terminal closes ends its
// session (its SessionEnd hook writes the registry and its log), which would race the removal of the test's folder:
// each agent gets a ctrl+d first, and the server is killed when every pane is back at its shell (10 s at most).
func stopTmux(bin, sock string, env []string) {
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		c.Env = env
		out, err := c.Output()
		return string(out), err
	}
	if panes, err := run("list-panes", "-a", "-F", "#{pane_id} #{pane_current_command}"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(panes), "\n") {
			if f := strings.Fields(l); len(f) == 2 && f[1] == "claude" {
				_, _ = run("send-keys", "-t", f[0], "C-d")
			}
		}
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if cmds, err := run("list-panes", "-a", "-F", "#{pane_current_command}"); err != nil ||
			!slices.Contains(strings.Fields(cmds), "claude") {
			break
		}
	}
	_, _ = run("kill-server")
}
