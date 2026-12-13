package tmux

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
)

func TestLifecycleCommands(t *testing.T) {
	ctx := context.Background()
	f := &fake{out: map[string]string{"new-session": "$4" + sep + "@7" + sep + "%12\n", "display-message": "-zsh\n"}}
	m, _ := newMux(f)
	if !m.Groups(ctx) {
		t.Error("tmux keeps groups in @baton_group")
	}
	ws, tab, pane, err := m.CreateWorkspace(ctx, "/t/x", "6424 x.y", "RC16")
	if err != nil || ws != "$4" || tab != "@7" || pane != "%12" {
		t.Fatalf("CreateWorkspace %q %q %q %v", ws, tab, pane, err)
	}
	procs, err := m.Foreground(ctx, "%12")
	if err != nil || !reflect.DeepEqual(procs, []string{"zsh"}) {
		t.Fatalf("Foreground %q %v", procs, err)
	}
	for _, err := range []error{
		m.CloseWorkspace(ctx, "$4"),
		m.RenameWorkspace(ctx, "$4", "6424 x · check"),
		m.SetGroup(ctx, "$4", "RC16"),
		m.SetGroup(ctx, "$4", ""),
		m.ReportGroup(ctx, "RC16", mux.Metadata{Source: "task", Set: [][2]string{{"wip", "2/3"}}, Clear: []string{"wip_over"}}),
		m.CloseTab(ctx, "@7"),
		m.RenameTab(ctx, "@7", "dev"),
		m.Run(ctx, "%12", "task cycle x --watch"),
		m.MovePane(ctx, "%3", "%12", "right"),
		m.MovePane(ctx, "%3", "%12", "down"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := [][]string{
		{"new-session", "-d", "-s", "6424 x_y", "-c", "/t/x", "-P", "-F", "#{session_id}|~|#{window_id}|~|#{pane_id}"},
		{"set-option", "-t", "$4", "@baton_label", "6424 x.y", ";", "set-option", "-t", "$4", "@baton_group", "RC16"},
		{"display-message", "-p", "-t", "%12", "#{pane_current_command}"},
		{"kill-session", "-t", "$4"},
		{"set-option", "-t", "$4", "@baton_label", "6424 x · check"},
		{"set-option", "-t", "$4", "@baton_group", "RC16"},
		{"set-option", "-u", "-t", "$4", "@baton_group"},
		{"set-option", "-g", "@baton_group_RC16_wip", "2/3", ";", "set-option", "-g", "-u", "@baton_group_RC16_wip_over"},
		{"kill-window", "-t", "@7"},
		{"rename-window", "-t", "@7", "dev"},
		{"send-keys", "-t", "%12", "-l", "task cycle x --watch", ";", "send-keys", "-t", "%12", "Enter"},
		{"join-pane", "-d", "-s", "%3", "-t", "%12", "-h"},
		{"join-pane", "-d", "-s", "%3", "-t", "%12", "-v"},
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls\n got %q\nwant %q", f.calls, want)
	}
}

// A label already taken as a session name: tmux names the session itself.
func TestCreateWorkspaceDuplicate(t *testing.T) {
	ctx := context.Background()
	f := &fakeDup{fake: fake{out: map[string]string{"new-session": "$5" + sep + "@8" + sep + "%13\n"}}}
	m, _ := newMux(&f.fake)
	m.run = f.run
	ws, _, _, err := m.CreateWorkspace(ctx, "/t", "dev", "")
	if err != nil || ws != "$5" {
		t.Fatalf("CreateWorkspace %q %v", ws, err)
	}
	if len(f.calls) != 3 || f.calls[1][2] != "-c" {
		t.Errorf("calls %q", f.calls)
	}
}

type fakeDup struct {
	fake
	tried bool
}

func (f *fakeDup) run(ctx context.Context, stdin string, args []string) (string, error) {
	if args[0] == "new-session" && !f.tried {
		f.tried = true
		f.calls = append(f.calls, args)
		return "", errors.New("tmux new-session: duplicate session: dev")
	}
	return f.fake.run(ctx, stdin, args)
}
