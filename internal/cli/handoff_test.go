package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// handoff prompts the agent and waits until it worked and is idle again.
func TestHandoff(t *testing.T) {
	w := newLifeWorld(t, nil)
	must(t)(w.run("new", "-", "ho", "--repo", "api", "--no-open"))
	sp, sg, st := handoffPoll, handoffGrace, handoffTimeout
	t.Cleanup(func() { handoffPoll, handoffGrace, handoffTimeout = sp, sg, st })
	handoffPoll, handoffGrace, handoffTimeout = time.Millisecond, time.Hour, time.Second
	m := &workThenIdle{Mux: &fake.Mux{Agents: []mux.Agent{{Name: "old", PaneID: "w1:p1"}}}}
	host.Mux = m
	if code, out, errw := w.run("handoff", "ho", "old"); code != 0 || !strings.Contains(out+errw, "TASK.md of ho updated by old") ||
		!m.Has("prompt old | This work is moving to a dedicated session for task ho.") {
		t.Errorf("handoff: %d %s %s %v", code, out, errw, m.Calls)
	}
	if code, _, _ := w.run("handoff", "ho", "nobody"); code == 0 {
		t.Error("handoff to nobody succeeded")
	}
}

// workThenIdle is an agent that works for three polls, then waits.
type workThenIdle struct {
	*fake.Mux
	n int
}

func (m *workThenIdle) Agent(ctx context.Context, name string) (mux.Agent, bool, error) {
	a, ok, err := m.Mux.Agent(ctx, name)
	if m.n++; m.n <= 3 {
		a.Status = "working"
	} else {
		a.Status = "idle"
	}
	return a, ok, err
}
