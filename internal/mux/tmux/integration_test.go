package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// TestRealTmux drives a tmux server of its own (-L, no config): skipped when tmux is not installed. Its panes run sh,
// and nu and fish when installed: StartAgent must start the agent from a shell that is not POSIX too.
func TestRealTmux(t *testing.T) {
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux not installed")
	}
	for _, sh := range []string{"sh", "nu", "fish"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		t.Run(sh, func(t *testing.T) { realTmux(t, bin, path) })
	}
}

func realTmux(t *testing.T, bin, shell string) {
	ctx := context.Background()
	// a socket per run: a server killed by the last run (go test -count) may still be going away
	sock := fmt.Sprintf("baton-test-%d-%s-%d", os.Getpid(), filepath.Base(shell), time.Now().UnixNano())
	dir := t.TempDir()
	tm := func(args ...string) string {
		t.Helper()
		c := exec.Command(bin, append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		c.Env = append(os.Environ(), "SHELL="+shell, "TMUX=")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tm("new-session", "-d", "-s", "task", "-x", "200", "-y", "50", "-c", dir)
	t.Cleanup(func() { _ = exec.Command(bin, "-L", sock, "kill-server").Run() })
	tm("set-option", "-t", "task", "@baton_label", "8880 migracao")
	server := tm("display-message", "-p", "-t", "task", "#{socket_path},#{pid}")

	var entries []agentstate.Entry
	m := New(bin, sock)
	m.Agents = func() []agentstate.Entry { return entries }
	m.Wait = 10 * time.Second

	snap, err := m.Snapshot(ctx)
	if err != nil || len(snap.Workspaces) != 1 || snap.Workspaces[0].Label != "8880 migracao" || len(snap.Agents) != 0 {
		t.Fatalf("snapshot %+v %v", snap, err)
	}
	ws := snap.Workspaces[0].ID
	tab, pane, err := m.CreateTab(ctx, ws, dir, "build")
	if err != nil {
		t.Fatal(err)
	}
	right, err := m.Split(ctx, pane, "right", dir, 0.6)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RenamePane(ctx, pane, "implementer"); err != nil {
		t.Fatal(err)
	}
	ps, err := m.Panes(ctx, ws)
	if err != nil || len(ps) != 3 || ps[1].ID != pane || ps[1].Label != "implementer" || ps[1].TabID != tab || ps[2].ID != right {
		t.Fatalf("panes %+v %v", ps, err)
	}
	if err := m.Report(ctx, ws, mux.Metadata{Source: "task", Set: [][2]string{{"stage", "build"}}}); err != nil {
		t.Fatal(err)
	}
	if v := tm("show-options", "-v", "-t", ws, "@baton_task_stage"); v != "build" {
		t.Errorf("token %q", v)
	}

	// an "agent": tee writes what it is sent; its hook is the entry the test adds
	out := filepath.Join(dir, "in.txt")
	start := mux.Start{Name: "t8880-impl", Kind: "tee", Pane: pane, Dir: dir, Args: []string{out}}
	entries = []agentstate.Entry{{Session: "u1", Status: "idle", Pane: pane, Tmux: server}}
	if err := waitShell(ctx, m, start); err != nil {
		t.Fatalf("start: %v", err)
	}
	// the entry is there before tee runs, so StartAgent may return while the start script is still between its
	// commands (its rm is not a shell, its sh is): the pane holds the agent once the script has exec'd tee
	runs := func() bool { return tm("display-message", "-p", "-t", pane, "#{pane_current_command}") == "tee" }
	for end := time.Now().Add(5 * time.Second); !runs() && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	a, ok, err := m.Agent(ctx, "t8880-impl")
	if err != nil || !ok || a.Session != "u1" || a.Status != "idle" || a.TabID != tab {
		t.Fatalf("agent %+v %v %v", a, ok, err)
	}
	if err := m.Prompt(ctx, "t8880-impl", "Task 8880, build."); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for i := 0; i < 100; i++ {
		if got, _ = os.ReadFile(out); strings.Contains(string(got), "Task 8880, build.") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(string(got), "Task 8880, build.") {
		t.Errorf("the agent read %q", got)
	}
	if err := m.Swap(ctx, pane, right); err != nil {
		t.Fatal(err)
	}
	if err := m.Focus(ctx, mux.Focus{Workspace: ws, Tab: tab, Agent: pane}); err != nil {
		t.Errorf("focus: %v", err)
	}
	_ = m.Notify(ctx, "8880", "ready", "") // no client attached: tmux may refuse it, the call must not hang
	if err := m.ClosePane(ctx, pane); err != nil {
		t.Fatal(err)
	}
	forgot := ""
	m.Forget = func(s string) { forgot = s }
	if _, ok, _ := m.Agent(ctx, "t8880-impl"); ok || forgot != "u1" {
		t.Errorf("closed pane: agent %v, forgot %q", ok, forgot)
	}
}

// waitShell starts the agent, retrying while the pane's shell is still loading.
func waitShell(ctx context.Context, m Mux, s mux.Start) error {
	for i := 0; ; i++ {
		err := m.StartAgent(ctx, s)
		if !errors.Is(err, mux.ErrShellLoading) || i == 50 {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
