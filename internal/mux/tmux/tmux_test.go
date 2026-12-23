package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// fake answers list-panes with its rows and records every other call.
type fake struct {
	rows  []string
	calls [][]string
	stdin []string
	fail  map[string]error // by subcommand
	out   map[string]string
}

func (f *fake) run(_ context.Context, stdin string, args []string) (string, error) {
	f.calls = append(f.calls, args)
	f.stdin = append(f.stdin, stdin)
	sub := args[0]
	if sub == "-L" || sub == "-S" {
		sub = args[2]
	}
	if err := f.fail[sub]; err != nil {
		return "", err
	}
	if sub == "list-panes" {
		return strings.Join(f.rows, "\n") + "\n", nil
	}
	return f.out[sub], nil
}

const server = "/tmp/tmux-501/default,42"

func line(session, label, window, wname, pane, plabel, agent, command string) string {
	return strings.Join([]string{session, "s" + session[1:], label, "", window, wname, pane, plabel, agent, command,
		"/t/" + pane[1:], server}, sep)
}

func newMux(f *fake, entries ...agentstate.Entry) (Mux, *[]string) {
	forgot := &[]string{}
	m := Mux{Bin: "tmux", run: f.run, Agents: func() []agentstate.Entry { return entries },
		Forget: func(s string) { *forgot = append(*forgot, s) }, Wait: time.Millisecond, Sleep: func(time.Duration) {}}
	return m, forgot
}

func TestSnapshot(t *testing.T) {
	f := &fake{rows: []string{
		line("$1", "WS 8880", "@1", "cycle", "%1", "", "", "zsh"),
		line("$1", "WS 8880", "@2", "build", "%2", "implementer", "t8880-impl", "claude"),
		line("$1", "WS 8880", "@2", "build", "%3", "reviewer", "t8880-review", "claude"),
		line("$2", "", "@3", "x", "%4", "", "", "node"),
	}}
	m, forgot := newMux(f,
		agentstate.Entry{Session: "s3", Status: "blocked", Pane: "%3", Tmux: server, Name: "t8880-review"},
		agentstate.Entry{Session: "s2", Status: "working", Pane: "%2", Tmux: server, Cwd: "/w"},
		agentstate.Entry{Session: "old", Status: "idle", Pane: "%2", Tmux: server},  // an older agent of the pane
		agentstate.Entry{Session: "gone", Status: "idle", Pane: "%1", Tmux: server}, // back at its shell
		agentstate.Entry{Session: "other", Status: "idle", Pane: "%4", Tmux: "/tmp/x,1"},
	)
	snap, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := mux.Snapshot{
		Workspaces: []mux.Workspace{{ID: "$1", Label: "WS 8880", AgentStatus: "blocked"}, {ID: "$2"}},
		Tabs: []mux.Tab{{ID: "@1", Label: "cycle", WorkspaceID: "$1"},
			{ID: "@2", Label: "build", WorkspaceID: "$1", AgentStatus: "blocked"}, {ID: "@3", Label: "x", WorkspaceID: "$2"}},
		Agents: []mux.Agent{
			{PaneID: "%2", TabID: "@2", WorkspaceID: "$1", Name: "t8880-impl", Session: "s2", Status: "working", Cwd: "/w"},
			{PaneID: "%3", TabID: "@2", WorkspaceID: "$1", Name: "t8880-review", Session: "s3", Status: "blocked", Cwd: "/t/3"},
		},
	}
	if !reflect.DeepEqual(snap, want) {
		t.Errorf("snapshot\n got %+v\nwant %+v", snap, want)
	}
	if !reflect.DeepEqual(*forgot, []string{"old", "gone"}) {
		t.Errorf("forgot %v", *forgot)
	}
	ps, err := m.Panes(context.Background(), "$1")
	if err != nil || len(ps) != 3 || ps[1] != (mux.Pane{ID: "%2", TabID: "@2", WorkspaceID: "$1", Label: "implementer", AgentStatus: "working", Cwd: "/t/2"}) {
		t.Errorf("panes %+v %v", ps, err)
	}
	if _, err := m.Panes(context.Background(), "$9"); err == nil {
		t.Error("panes of a missing session")
	}
	if a, ok, _ := m.Agent(context.Background(), "t8880-review"); !ok || a.Session != "s3" {
		t.Errorf("agent %+v %v", a, ok)
	}
	if _, ok, _ := m.Agent(context.Background(), ""); ok {
		t.Error("an empty name matched")
	}
}

// An agent baton started whose first hook has not come shows as unknown; it leaves when the pane is at its shell.
func TestStartedNotHooked(t *testing.T) {
	f := &fake{rows: []string{line("$1", "", "@1", "w", "%1", "", "t1-impl", "claude"), line("$1", "", "@1", "w", "%2", "", "t1-review", "bash")}}
	m, _ := newMux(f)
	snap, _ := m.Snapshot(context.Background())
	if len(snap.Agents) != 1 || snap.Agents[0].Status != "unknown" || snap.Agents[0].Name != "t1-impl" {
		t.Errorf("agents %+v", snap.Agents)
	}
}

func TestCommands(t *testing.T) {
	ctx := context.Background()
	f := &fake{out: map[string]string{"new-window": "@5" + sep + "%9\n", "split-window": "%10\n"}}
	m, _ := newMux(f)
	m.Socket = "baton"
	tab, pane, err := m.CreateTab(ctx, "$1", "/t", "build")
	if err != nil || tab != "@5" || pane != "%9" {
		t.Fatalf("CreateTab %q %q %v", tab, pane, err)
	}
	if p, err := m.Split(ctx, "%9", "right", "/t", 0.6); err != nil || p != "%10" {
		t.Fatalf("Split %q %v", p, err)
	}
	m.Socket = "/run/x.sock"
	_, _ = m.Split(ctx, "%1", "down", "/", 0)
	_ = m.RenamePane(ctx, "%9", "implementer")
	_ = m.Report(ctx, "$1", mux.Metadata{Source: "task", Set: [][2]string{{"stage", "build"}, {"pr.url", "u"}}, Clear: []string{"blocked"}})
	_ = m.Report(ctx, "$1", mux.Metadata{Source: "task"})
	_ = m.Swap(ctx, "%1", "%2")
	_ = m.ClosePane(ctx, "%2")
	_ = m.RenameAgent(ctx, "%9", "t1-impl")
	want := [][]string{
		{"-L", "baton", "new-window", "-d", "-t", "$1:", "-c", "/t", "-n", "build", "-P", "-F", "#{window_id}|~|#{pane_id}"},
		{"-L", "baton", "split-window", "-d", "-t", "%9", "-h", "-c", "/t", "-l", "40%", "-P", "-F", "#{pane_id}"},
		{"-S", "/run/x.sock", "split-window", "-d", "-t", "%1", "-v", "-c", "/", "-P", "-F", "#{pane_id}"},
		{"-S", "/run/x.sock", "set-option", "-p", "-t", "%9", "@baton_pane", "implementer", ";", "select-pane", "-t", "%9", "-T", "implementer"},
		{"-S", "/run/x.sock", "set-option", "-t", "$1", "@baton_task_stage", "build", ";", "set-option", "-t", "$1", "@baton_task_pr_url", "u", ";",
			"set-option", "-u", "-t", "$1", "@baton_task_blocked"},
		{"-S", "/run/x.sock", "swap-pane", "-d", "-s", "%1", "-t", "%2"},
		{"-S", "/run/x.sock", "kill-pane", "-t", "%2"},
		{"-S", "/run/x.sock", "set-option", "-p", "-t", "%9", "@baton_agent", "t1-impl"},
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls\n got %q\nwant %q", f.calls, want)
	}
}

func TestStartAgent(t *testing.T) {
	ctx := context.Background()
	start := mux.Start{Name: "t1-impl", Kind: "claude", Pane: "%1", Dir: "/t", Args: []string{"-n", "a b"}}

	f := &fake{rows: []string{line("$1", "", "@1", "w", "%1", "", "", "zsh")}}
	hooked := false
	m, _ := newMux(f)
	m.ScriptDir = t.TempDir()
	m.Agents = func() []agentstate.Entry {
		if !hooked {
			return nil
		}
		return []agentstate.Entry{{Session: "u1", Status: "idle", Pane: "%1", Tmux: server}}
	}
	if err := m.StartAgent(ctx, start); !errors.Is(err, mux.ErrAgentNotReady) {
		t.Fatalf("no hook: %v", err)
	}
	// only `sh <file>` is typed (any shell runs it: nu, fish); the file is the POSIX start script
	scripts, _ := filepath.Glob(filepath.Join(m.ScriptDir, "baton-start-*.sh"))
	if len(scripts) != 1 {
		t.Fatalf("scripts %v", scripts)
	}
	want := []string{"set-option", "-p", "-t", "%1", "@baton_agent", "t1-impl", ";", "send-keys", "-t", "%1", "-l",
		"sh " + scripts[0], ";", "send-keys", "-t", "%1", "Enter"}
	if !reflect.DeepEqual(f.calls[1], want) {
		t.Errorf("start\n got %q\nwant %q", f.calls[1], want)
	}
	if b, _ := os.ReadFile(scripts[0]); string(b) != mux.Script(start) {
		t.Errorf("script %q", b)
	}
	// the agent is up and its hook ran
	f.rows = []string{line("$1", "", "@1", "w", "%1", "", "t1-impl", "claude")}
	hooked = true
	if err := m.Prompt(ctx, "t1-impl", "Task 1, build.\nline 2"); err != nil {
		t.Fatal(err)
	}
	n := len(f.calls)
	if !reflect.DeepEqual(f.calls[n-2], []string{"load-buffer", "-b", "baton-1", "-", ";", "paste-buffer", "-d", "-p", "-b", "baton-1", "-t", "%1"}) ||
		f.stdin[n-2] != "Task 1, build.\nline 2" || !reflect.DeepEqual(f.calls[n-1], []string{"send-keys", "-t", "%1", "Enter"}) {
		t.Errorf("prompt %q", f.calls[n-2:])
	}
	if err := m.StartAgent(ctx, start); err == nil || !strings.Contains(err.Error(), "already runs t1-impl") {
		t.Errorf("busy pane: %v", err)
	}
	// a shell still loading its rc file
	f.rows = []string{line("$1", "", "@1", "w", "%1", "", "", "direnv")}
	if err := m.StartAgent(ctx, start); !errors.Is(err, mux.ErrShellLoading) {
		t.Errorf("loading: %v", err)
	}
	if err := m.Prompt(ctx, "t9-impl", "x"); !errors.Is(err, ErrNoAgent) {
		t.Errorf("no agent: %v", err)
	}
}

func TestNotifyFocus(t *testing.T) {
	ctx := context.Background()
	f := &fake{fail: map[string]error{"switch-client": errors.New("no client"), "display-message": errors.New("no client")}}
	m, _ := newMux(f)
	shown := ""
	if err := m.Notify(ctx, "8880", "ready", ""); err == nil {
		t.Error("nothing showed it")
	}
	m.Notifier = func(_ context.Context, title, body string) error { shown = title + ": " + body; return nil }
	if err := m.Notify(ctx, "8880", "ready", ""); err != nil || shown != "8880: ready" {
		t.Errorf("notify %v %q", err, shown)
	}
	f.calls = nil
	if err := m.Focus(ctx, mux.Focus{Workspace: "$1", Tab: "@2", Agent: "%3"}); err != nil {
		t.Fatalf("focus with no client: %v", err)
	}
	if len(f.calls) != 3 || f.calls[1][0] != "select-window" || f.calls[2][0] != "select-pane" {
		t.Errorf("focus %q", f.calls)
	}
}

func TestOptionKey(t *testing.T) {
	if k := optionKey("task", "pr.url-x"); k != "@baton_task_pr_url_x" {
		t.Errorf("optionKey = %q", k)
	}
}

// An agent waiting on the user for days keeps its session: tmux checks an entry by its pane, never by its age; an
// older session of the same pane (a newer one runs there now) is dropped.
func TestOldEntries(t *testing.T) {
	ctx := context.Background()
	f := &fake{rows: []string{line("$1", "", "@1", "w", "%1", "", "t1-impl", "claude")}}
	m, _ := newMux(f)
	old := time.Now().Add(-25 * time.Hour)
	var forgot []string
	m.Forget = func(s string) { forgot = append(forgot, s) }
	m.Agents = func() []agentstate.Entry {
		return []agentstate.Entry{{Session: "u2", Status: "idle", Pane: "%1", Tmux: server, Updated: old},
			{Session: "u1", Status: "working", Pane: "%1", Tmux: server, Updated: old.Add(-time.Hour)}}
	}
	snap, err := m.Snapshot(ctx)
	if err != nil || len(snap.Agents) != 1 || snap.Agents[0].Session != "u2" || snap.Agents[0].Status != "idle" {
		t.Fatalf("snapshot %+v %v", snap.Agents, err)
	}
	if !reflect.DeepEqual(forgot, []string{"u1"}) {
		t.Errorf("forgot %v", forgot)
	}
	if err := m.Prompt(ctx, "t1-impl", "Task 1, check."); err != nil {
		t.Fatalf("prompt to an agent idle for 25h: %v", err)
	}
}

// A session without @baton_label (the user's own, even when named after the task) is no task's workspace: open does
// not reuse it, park and close never kill it (review f4).
func TestSessionWithoutLabelIsNoTask(t *testing.T) {
	f := &fake{rows: []string{
		strings.Replace(line("$1", "", "@1", "w", "%1", "", "", "zsh"), sep+"s1"+sep, sep+"my-task"+sep, 1),
		line("$2", board.WSLabel("my-task"), "@2", "dev", "%2", "", "", "zsh"),
	}}
	m, _ := newMux(f)
	snap, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := board.TaskWorkspace(snap, "my-task"); !ok || w.ID != "$2" {
		t.Errorf("task workspace = %+v %v, want $2", w, ok)
	}
	f.rows = f.rows[:1]
	snap, _ = m.Snapshot(context.Background())
	if w, ok := board.TaskWorkspace(snap, "my-task"); ok {
		t.Errorf("the user's session taken for the task: %+v", w)
	}
}

// Only "no server" and "not installed" say that nothing is on screen (the messages are tmux's own).
func TestSnapshotNotRunning(t *testing.T) {
	dir := t.TempDir()
	for msg, want := range map[string]bool{
		"no server running on /tmp/tmux-501/default":                            true,
		"error connecting to /tmp/tmux-501/default (No such file or directory)": true,
		"error connecting to /tmp/tmux-501/default (Permission denied)":         false,
		"lost server": false,
	} {
		bin := filepath.Join(dir, "tmux")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+msg+"' >&2\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := (Mux{Bin: bin}).Snapshot(context.Background()); err == nil || errors.Is(err, mux.ErrNotRunning) != want {
			t.Errorf("%s: %v", msg, err)
		}
	}
	if _, err := (Mux{Bin: "no-such-tmux-here"}).Snapshot(context.Background()); !errors.Is(err, mux.ErrNotRunning) {
		t.Errorf("not installed: %v", err)
	}
}
