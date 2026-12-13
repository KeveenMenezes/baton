package herdr

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// The life cycle's calls run the same herdr commands as the bash task's hj (dotfiles task/lib.sh, layout.sh).
func TestLifecycleCommands(t *testing.T) {
	ctx := context.Background()
	s := &script{answers: map[string]string{
		"workspace create": `{"result":{"workspace":{"workspace_id":"w9"},"tab":{"tab_id":"w9:t1"},"root_pane":{"pane_id":"w9:p1"}}}`,
		"pane get":         `{"result":{"pane":{"pane_id":"w9:p1","tab_id":"w9:t1"}}}`,
		"pane process-info": `{"result":{"process_info":{"foreground_processes":[` +
			`{"argv0":"/usr/bin/claude","name":"2.1"},{"argv0":"","name":"-zsh"}]}}}`,
	}}
	m := s.mux()
	ws, tab, pane, err := m.CreateWorkspace(ctx, "/t/x", "6424 x", "RC16")
	if err != nil || ws != "w9" || tab != "w9:t1" || pane != "w9:p1" {
		t.Fatalf("CreateWorkspace %q %q %q %v", ws, tab, pane, err)
	}
	if _, _, _, err := m.CreateWorkspace(ctx, "/t/x", "6424 · x", ""); err != nil {
		t.Fatal(err)
	}
	procs, err := m.Foreground(ctx, "w9:p1")
	if err != nil || !reflect.DeepEqual(procs, []string{"claude", "zsh"}) {
		t.Fatalf("Foreground %q %v", procs, err)
	}
	for _, err := range []error{
		m.CloseWorkspace(ctx, "w9"),
		m.RenameWorkspace(ctx, "w9", "6424 x · check"),
		m.SetGroup(ctx, "w9", "RC16"),
		m.SetGroup(ctx, "w9", ""),
		m.ReportGroup(ctx, "RC16", mux.Metadata{Source: "task", Set: [][2]string{{"wip", "2/3"}}, Clear: []string{"wip_over"}}),
		m.CloseTab(ctx, "w9:t2"),
		m.RenameTab(ctx, "w9:t1", "dev"),
		m.Run(ctx, "w9:p2", "/usr/bin/env 'task' 'cycle' 'x' '--watch'"),
		m.MovePane(ctx, "w2:p3", "w9:p1", "right"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"workspace create --cwd /t/x --label 6424 x --no-focus --group RC16",
		"workspace create --cwd /t/x --label 6424 · x --no-focus",
		"pane process-info --pane w9:p1",
		"workspace close w9",
		"workspace rename w9 6424 x · check",
		"workspace set-group w9 RC16",
		"workspace set-group w9 --clear",
		"group report-metadata RC16 --source task --token wip=2/3 --clear-token wip_over",
		"tab close w9:t2",
		"tab rename w9:t1 dev",
		"pane run w9:p2 /usr/bin/env 'task' 'cycle' 'x' '--watch'",
		"pane get w9:p1",
		"pane move w2:p3 --tab w9:t1 --target-pane w9:p1 --split right --no-focus",
	}
	if strings.Join(s.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(s.calls, "\n"), strings.Join(want, "\n"))
	}
}

// Ported from herdr_groups (dotfiles task/layout.sh): groups when `workspace create --help` names --group.
func TestGroups(t *testing.T) {
	ctx := context.Background()
	with := &script{answers: map[string]string{"workspace create": "Options:\n  --group <NAME>\n"}}
	if !with.mux().Groups(ctx) {
		t.Error("a herdr with --group has groups")
	}
	without := &script{answers: map[string]string{"workspace create": "Options:\n  --label <TEXT>\n"}}
	if without.mux().Groups(ctx) {
		t.Error("a herdr without --group has none")
	}
}

func TestCreateWorkspaceEmpty(t *testing.T) {
	s := &script{answers: map[string]string{"workspace create": `{"result":{}}`}}
	if _, _, _, err := s.mux().CreateWorkspace(context.Background(), "/t", "x", ""); err == nil {
		t.Fatal("an answer without a workspace is an error")
	}
}
