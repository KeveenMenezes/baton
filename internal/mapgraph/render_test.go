package mapgraph

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func node(id, label, status string) cycle.Node {
	return cycle.Node{ID: id, Kind: "service", Label: label, Status: status}
}

func edges(pairs ...string) []cycle.Edge {
	var out []cycle.Edge
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, cycle.Edge{From: pairs[i], To: pairs[i+1]})
	}
	return out
}

var maps = map[string]cycle.Map{
	"chain": {Nodes: []cycle.Node{node("api", "API endpoint", "doing"), node("svc", "Fee service", "done"), node("db", "fees table", "done")},
		Edges: edges("api", "svc", "svc", "db")},
	"diamond": {Nodes: []cycle.Node{node("ui", "Admin screen", "planned"), node("api", "API", "doing"), node("flag", "Feature flag", "done"), node("db", "Migration", "done")},
		Edges: edges("ui", "api", "ui", "flag", "api", "db", "flag", "db")},
	"failed": {Nodes: []cycle.Node{node("e2e", "E2E test", "planned"), node("api", "API", "planned"), node("ext", "Swap API", "failed"), node("doc", "Docs", "done")},
		Edges: edges("e2e", "api", "api", "ext")},
	"long": {Nodes: []cycle.Node{node("a", "Front", "planned"), node("b", "Back", "planned"), node("c", "Queue", "planned"), node("d", "Database with a very long label that is cut", "done")},
		Edges: edges("a", "b", "b", "c", "c", "d", "a", "d")},
	"fan": {Nodes: []cycle.Node{node("s", "Service", "doing"), node("x", "X", "done"), node("y", "Y", "done"), node("z", "Z", "planned"), node("w", "W", "planned")},
		Edges: edges("s", "x", "s", "y", "s", "z", "w", "y")},
	// two links swap rows in a gap (cli → watch and the dummy of bash → notes): one of them takes a jog channel
	"swap": {Nodes: []cycle.Node{node("cli", "baton CLI", "done"), node("screen", "screen effects", "doing"), node("watch", "watch daemon", "done"),
		node("bash", "bash task", "failed"), node("notes", "TASK.md notes", "planned"), node("launchd", "launchd agent", "planned"), node("herdr", "herdr", "planned")},
		Edges: edges("cli", "screen", "cli", "watch", "watch", "launchd", "screen", "herdr", "bash", "cli", "screen", "notes", "bash", "notes")},
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n%s\nwant\n%s", name, got, want)
	}
}

func TestCharts(t *testing.T) {
	for name, m := range maps {
		for _, f := range []struct {
			n    string
			flow Flow
		}{{"east", East}, {"south", South}} {
			golden(t, name+"."+f.n, strings.Join(Chart(m, f.flow), "\n")+"\n")
		}
	}
}

func TestRender(t *testing.T) {
	cases := map[string]Options{
		"render.wide":   {Cols: 120, Title: "t1  map", Color: false},
		"render.color":  {Cols: 120, Color: true},
		"render.narrow": {Cols: 50}, // east does not fit, south does
		"render.small":  {Cols: 30}, // nothing fits: work order only, lines cut
		"render.short":  {Cols: 120, Lines: 6},
	}
	for name, o := range cases {
		golden(t, name, Render(maps["diamond"], o))
	}
	golden(t, "render.empty", Render(cycle.Map{}, Options{Prog: "task", Cols: 80, Title: "T", Color: true}))
	golden(t, "render.failed", Render(maps["failed"], Options{Cols: 100}))
}

func TestClean(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"a [b] {c}; d|e#f\\g", 0, "a b c d e f g"},
		{"  many   spaces ", 0, "many spaces"},
		{"exactly-ten", 11, "exactly-ten"},
		{"Database with a very long label", 22, "Database with a very …"},
		// map.py's \s and strip() are Unicode (f3): checked with python3 -c 'import re; …'
		{"\u00a0Kafka\u2028topic\vlag\u3000\x1f", 0, "Kafka topic lag"},
		{"a\u200bb", 0, "a\u200bb"}, // zero-width space is not whitespace in Python
	}
	for _, c := range cases {
		if got := Clean(c.in, c.n); got != c.want {
			t.Errorf("Clean(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
