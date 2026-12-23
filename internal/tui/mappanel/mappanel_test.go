package mappanel

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func sample() cycle.Map {
	return cycle.Map{Nodes: []cycle.Node{{ID: "api", Kind: "service", Label: "API", Status: "done"},
		{ID: "db", Kind: "infra", Label: "Database", Status: "doing"}}, Edges: []cycle.Edge{{From: "api", To: "db"}}}
}

func TestFrame(t *testing.T) {
	tuitest.Golden(t, "wide", Frame(sample(), "t1  map", "baton", 80, 20))
	tuitest.Golden(t, "narrow", Frame(sample(), "t1  map", "baton", 30, 8))
}

// The panel redraws when the map changes and on a resize; ? shows the legend.
func TestPanel(t *testing.T) {
	m, sig, draws := sample(), "1", 0
	p := &panel.Model{Sig: func() string { return sig }, Key: Key, Cols: 80, Lines: 20,
		Frame: func(c, l int) string { draws++; return Frame(m, "t1  map", "baton", c, l) }}
	var tm tea.Model = p
	tm = tuitest.Drive(tm, p.Init())
	before := tm.View().Content
	m.Nodes[1].Status = "failed"
	sig = "2"
	tm = tuitest.Send(tm, panel.Msg("")) // what the tick does when Sig moved: a redraw
	if tm.View().Content == before {
		t.Error("the map changed but the frame did not")
	}
	tm = tuitest.Send(tm, tea.WindowSizeMsg{Width: 40, Height: 10})
	if draws != 3 {
		t.Errorf("draws %d", draws)
	}
	tm = tuitest.Send(tm, tuitest.Key("?"))
	if p.Message() != Help || !strings.Contains(tm.View().Content, "depends on") {
		t.Errorf("? %q", p.Message())
	}
	if Key("x") != nil {
		t.Error("x does something")
	}
}
