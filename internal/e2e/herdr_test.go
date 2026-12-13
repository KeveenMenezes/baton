//go:build herdr

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The cycle on a real herdr (go test -tags herdr ./internal/e2e): a herdr server of its own, never the user's. Its
// session is E2E_SESSION (default baton-e2e-<pid>) and its config folder a short temporary one (the socket's path
// has a length limit) with the shell set to /bin/sh, so the panes run the fake claude from the world's PATH and not
// the user's profile. Ported from the herdr part of e2e.sh (roles per stage, the workspace's stage tokens).
func TestCycleHerdr(t *testing.T) {
	herdrBin, err := exec.LookPath("herdr")
	if err != nil {
		t.Skip("herdr is not installed")
	}
	session := os.Getenv("E2E_SESSION")
	if session == "" {
		session = fmt.Sprintf("baton-e2e-%d", os.Getpid())
	}
	cfg, err := os.MkdirTemp("/tmp", "bh") // short: herdr's socket lives under it
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(cfg) })
	must(t, os.MkdirAll(filepath.Join(cfg, "herdr"), 0o755))
	must(t, os.WriteFile(filepath.Join(cfg, "herdr", "config.toml"), []byte("default_shell = \"/bin/sh\"\n"), 0o644))

	w := newWorld(t)
	dir := cycleTask(w)
	shim := w.script("herdr", fmt.Sprintf("#!/bin/sh\nXDG_CONFIG_HOME=%s exec %s --session %s \"$@\"\n", cfg, herdrBin, session))
	env := map[string]string{"BATON_MUX": "herdr", "TASK_CYCLE_ROLES": "1", "FAKE_CLAUDE_ACT": "1"}
	h := func(args ...string) string {
		t.Helper()
		c := exec.Command(shim, args...)
		c.Env = w.environ(env)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("herdr %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	srv := exec.Command(shim, "server")
	srv.Env = append(w.environ(env), "SHELL=/bin/sh") // the panes (and so the agents) inherit the server's env
	srv.Dir = dir
	must(t, srv.Start())
	t.Cleanup(func() {
		_ = exec.Command(shim, "server", "stop").Run()
		_ = srv.Process.Kill()
		_ = srv.Wait()
	})
	for end := time.Now().Add(10 * time.Second); exec.Command(shim, "workspace", "list").Run() != nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the test's herdr server did not start")
		}
	}
	if ws := h("workspace", "list"); strings.Contains(ws, `"label"`) {
		t.Fatalf("session %s is not a fresh one (is it the user's?): %s", session, ws)
	}
	h("workspace", "create", "--cwd", dir, "--label", "t1")
	time.Sleep(500 * time.Millisecond) // the pane's shell reaches its prompt

	wait := func(what string, ok func(s stageState) bool) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); ; time.Sleep(300 * time.Millisecond) {
			s := w.stage(dir, env)
			if ok(s) {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waiting for %s: %+v\nagents:\n%s\npanes:\n%s", what, s, w.claudeLog(), h("pane", "list"))
			}
		}
	}
	w.ok(dir, env, "stage", ".", "build")
	wait("the plan", func(s stageState) bool { return s.Ready != nil && s.Ready.Kind == "plan" })
	w.ok(dir, env, "approve", ".")
	wait("the ship", func(s stageState) bool { return s.Stage == "check" && s.Ready != nil && s.Ready.Next == "ship" })
	w.ok(dir, env, "stage", ".", "ship")

	log := w.claudeLog()
	for _, want := range []string{"Task t1, build.", "Task t1, plan-approved.", "Task t1, check.", "Task t1, test."} {
		if !strings.Contains(log, want) {
			t.Errorf("the agents' log lacks %q:\n%s", want, log)
		}
	}
	if a := h("agent", "get", "t-impl"); !strings.Contains(a, `"workspace_id"`) {
		t.Errorf("the implementer is not a herdr agent: %s", a)
	}
	// the reviewer and the tester ran in tabs of their own in the task's workspace (task_role_tab)
	if tabs := h("tab", "list", "--workspace", "w1"); !strings.Contains(tabs, `"label":"review"`) ||
		!strings.Contains(tabs, `"label":"test"`) {
		t.Errorf("no review/test tab in the task's workspace: %s", tabs)
	}

	// visual sync --names: the workspace's old label back to the standard one
	h("workspace", "rename", "w1", "t1 · ship")
	w.ok(dir, env, "visual", "sync", "--names")
	if ws := h("workspace", "list"); !strings.Contains(ws, `"label":"t1"`) {
		t.Errorf("visual sync --names did not rename the workspace: %s", ws)
	}
}
