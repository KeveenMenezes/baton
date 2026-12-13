package cycle

import (
	"fmt"
	"regexp"
	"strings"
)

// The change map (.task/map.json): what the change touches and what depends on what. An edge From → To means
// "From depends on To". A node that depends, directly or not, on a failed node shows as blocked.
// Ported from dotfiles task/map.py; render lives in internal/mapgraph.

// Node kinds and statuses.
var (
	NodeKinds    = []string{"external", "service", "data", "flag", "test", "api"}
	NodeStatuses = []string{"planned", "doing", "done", "failed"}
)

var oldStatus = map[string]string{"planejado": "planned", "fazendo": "doing", "feito": "done", "falhou": "failed", "bloqueado": "blocked"}

// NormStatus maps a status written before the panels went English.
func NormStatus(s string) string {
	if n, ok := oldStatus[s]; ok {
		return n
	}
	return s
}

// Glyphs of the shown statuses, in legend order.
var (
	glyphOrder = []string{"planned", "doing", "done", "failed", "blocked"}
	glyph      = map[string]string{"planned": "○", "doing": "◐", "done": "●", "failed": "✗", "blocked": "⊘"}
	mermaidCls = map[string]string{
		"planned": "fill:#3a3a3a,stroke:#6b6b6b,color:#d0d0d0",
		"doing":   "fill:#ffc066,stroke:#b38640,color:#000",
		"done":    "fill:#98c379,stroke:#5f8a46,color:#000",
		"failed":  "fill:#f44747,stroke:#a02f2f,color:#fff",
		"blocked": "fill:#c678dd,stroke:#8a4f9c,color:#fff",
	}
)

// Glyph is the mark of a shown status (planned, doing, done, failed, blocked).
func Glyph(status string) string { return glyph[status] }

// Shown is the shown statuses in legend order.
func Shown() []string { return append([]string(nil), glyphOrder...) }

// Node is one thing the change touches.
type Node struct {
	ID, Kind, Label, Summary, Status, Link string
}

// Edge says From depends on To.
type Edge struct{ From, To string }

// Map is the whole change map.
type Map struct {
	Nodes []Node
	Edges []Edge
}

var nodeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func oneOf(s string, list []string) bool {
	for _, x := range list {
		if s == x {
			return true
		}
	}
	return false
}

// Node returns the index of node id, or an error that names it.
func (m Map) Node(id string) (int, error) {
	for i, n := range m.Nodes {
		if n.ID == id {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no node '%s' in the map (task map <id> add-node first)", id)
}

// AddNode adds a node (status "" means planned).
func (m Map) AddNode(n Node) (Map, error) {
	if !oneOf(n.Kind, NodeKinds) {
		return m, fmt.Errorf("kind '%s': one of %s", n.Kind, strings.Join(NodeKinds, " "))
	}
	if n.Status == "" {
		n.Status = "planned"
	}
	n.Status = NormStatus(n.Status)
	if !oneOf(n.Status, NodeStatuses) {
		return m, fmt.Errorf("status '%s': one of %s", n.Status, strings.Join(NodeStatuses, " "))
	}
	if !nodeID.MatchString(n.ID) {
		return m, fmt.Errorf("node id '%s': letters, digits, - and _ only", n.ID)
	}
	if _, err := m.Node(n.ID); err == nil {
		return m, fmt.Errorf("node '%s' already in the map", n.ID)
	}
	m.Nodes = append(append([]Node{}, m.Nodes...), n)
	return m, nil
}

// AddEdge records that from depends on to; changed is false when the edge was there already.
func (m Map) AddEdge(from, to string) (out Map, changed bool, err error) {
	if _, err := m.Node(from); err != nil {
		return m, false, err
	}
	if _, err := m.Node(to); err != nil {
		return m, false, err
	}
	if from == to {
		return m, false, fmt.Errorf("a node cannot depend on itself")
	}
	for _, e := range m.Edges {
		if e.From == from && e.To == to {
			return m, false, nil
		}
	}
	if m.reaches(to, from) {
		return m, false, fmt.Errorf("'%s' already depends on '%s': this edge would make a cycle", to, from)
	}
	m.Edges = append(append([]Edge{}, m.Edges...), Edge{from, to})
	return m, true, nil
}

// Set changes a node's status.
func (m Map) Set(id, status string) (Map, error) {
	status = NormStatus(status)
	if !oneOf(status, NodeStatuses) {
		return m, fmt.Errorf("status '%s': one of %s", status, strings.Join(NodeStatuses, " "))
	}
	i, err := m.Node(id)
	if err != nil {
		return m, err
	}
	m.Nodes = append([]Node{}, m.Nodes...)
	m.Nodes[i].Status = status
	return m, nil
}

func (m Map) deps() map[string][]string {
	d := map[string][]string{}
	for _, n := range m.Nodes {
		d[n.ID] = nil
	}
	for _, e := range m.Edges {
		d[e.From] = append(d[e.From], e.To)
	}
	return d
}

func (m Map) reaches(a, b string) bool {
	d, seen, todo := m.deps(), map[string]bool{}, []string{a}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if x == b {
			return true
		}
		if !seen[x] {
			seen[x] = true
			todo = append(todo, d[x]...)
		}
	}
	return false
}

// Effective is the status each node shows: blocked for anything that depends on a failed node.
func (m Map) Effective() map[string]string {
	out := map[string]string{}
	var failed []string
	for _, n := range m.Nodes {
		out[n.ID] = n.Status
		if n.Status == "failed" {
			failed = append(failed, n.ID)
		}
	}
	for _, n := range m.Nodes {
		if n.Status == "failed" {
			continue
		}
		for _, f := range failed {
			if m.reaches(n.ID, f) {
				out[n.ID] = "blocked"
				break
			}
		}
	}
	return out
}

// Order is the work order: dependencies first; ties keep the order the nodes were added (a cycle in a hand-edited
// file is broken at the first node left).
func (m Map) Order() []Node {
	d := m.deps()
	done := map[string]bool{}
	var out []Node
	for len(out) < len(m.Nodes) {
		var ready []Node
		for _, n := range m.Nodes {
			if done[n.ID] {
				continue
			}
			ok := true
			for _, x := range d[n.ID] {
				if !done[x] {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			for _, n := range m.Nodes {
				if !done[n.ID] {
					ready = []Node{n}
					break
				}
			}
		}
		for _, n := range ready {
			done[n.ID] = true
			out = append(out, n)
		}
	}
	return out
}

// OrderText is `task map order`: "1. id [shown] label" per line.
func (m Map) OrderText() string {
	eff := m.Effective()
	var b strings.Builder
	for i, n := range m.Order() {
		fmt.Fprintf(&b, "%d. %s [%s] %s\n", i+1, n.ID, eff[n.ID], n.Label)
	}
	return b.String()
}

var notMermaid = regexp.MustCompile(`[^A-Za-z0-9_]`)

// Mermaid is the map as a Mermaid flowchart (for the PR description).
func (m Map) Mermaid() string {
	eff := m.Effective()
	mid := func(s string) string { return notMermaid.ReplaceAllString(s, "_") }
	q := func(s string) string { return strings.ReplaceAll(s, `"`, "#quot;") }
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	for _, n := range m.Nodes {
		fmt.Fprintf(&b, "  %s[\"%s\"]:::%s\n", mid(n.ID), q(glyph[eff[n.ID]]+" "+n.Label), eff[n.ID])
	}
	for _, e := range m.Edges {
		fmt.Fprintf(&b, "  %s --> %s\n", mid(e.From), mid(e.To))
	}
	for _, n := range m.Nodes {
		if n.Link != "" {
			fmt.Fprintf(&b, "  click %s \"%s\"\n", mid(n.ID), q(n.Link))
		}
	}
	for _, s := range glyphOrder {
		fmt.Fprintf(&b, "  classDef %s %s\n", s, mermaidCls[s])
	}
	return b.String()
}
