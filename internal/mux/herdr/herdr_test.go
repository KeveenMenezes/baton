package herdr

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
)

func TestSnapshot(t *testing.T) {
	bin, _ := filepath.Abs("testdata/herdr")
	s, err := New(bin).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Agents) != 1 || s.Agents[0].Session != "s-impl" || s.Agents[0].Status != "idle" || s.Agents[0].TabID != "t1" {
		t.Errorf("agents %+v", s.Agents)
	}
	if len(s.Workspaces) != 1 || s.Workspaces[0].Label != "t1 · build" || s.Workspaces[0].Group != "g" {
		t.Errorf("workspaces %+v", s.Workspaces)
	}
	if len(s.Tabs) != 1 || s.Tabs[0].WorkspaceID != "w1" || s.Tabs[0].AgentStatus != "working" {
		t.Errorf("tabs %+v", s.Tabs)
	}
}

// A list that fails leaves the others in the snapshot and returns the error (status ignores it, as the bash
// `|| echo '{}'`).
func TestSnapshotPartial(t *testing.T) {
	t.Setenv("FAKE_TAB_FAIL", "1")
	bin, _ := filepath.Abs("testdata/herdr")
	s, err := New(bin).Snapshot(context.Background())
	if err == nil || len(s.Tabs) != 0 || len(s.Agents) != 1 {
		t.Errorf("err %v, snapshot %+v", err, s)
	}
}

func TestSnapshotMissing(t *testing.T) {
	s, err := New(filepath.Join(t.TempDir(), "nope")).Snapshot(context.Background())
	if err == nil || len(s.Agents)+len(s.Tabs)+len(s.Workspaces) != 0 {
		t.Errorf("err %v, snapshot %+v", err, s)
	}
}

// Only "no server" and "not installed" say that nothing is on screen.
func TestSnapshotNotRunning(t *testing.T) {
	for _, c := range []struct {
		name, errOut string
		err          error
		want         bool
	}{
		{"no server", `{"id":"x","error":{"code":"server_not_running","message":"no herdr server is running at /s"}}`, errors.New("exit status 1"), true},
		{"not installed", "", &exec.Error{Name: "herdr", Err: exec.ErrNotFound}, true},
		{"other", `{"id":"x","error":{"code":"timeout"}}`, errors.New("exit status 1"), false},
	} {
		m := New("")
		m.run = func(context.Context, []string) ([]byte, []byte, error) { return nil, []byte(c.errOut), c.err }
		if _, err := m.Snapshot(context.Background()); err == nil || errors.Is(err, mux.ErrNotRunning) != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
