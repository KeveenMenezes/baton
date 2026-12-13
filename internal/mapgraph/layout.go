package mapgraph

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

// Flow is the direction the edges run.
type Flow int

// The flows render tries, in order.
const (
	East Flow = iota
	South
)

type item struct {
	text, status string // the label shown in the box (glyph + label); "" for a dummy
	layer        int
	idx          int     // add order (ties)
	key          float64 // barycenter while ordering
	ext, pos     int     // extent and start on the cross axis
	preds, succs []*item
}

func (it *item) dummy() bool { return it.text == "" }
func (it *item) center() int { return it.pos + it.ext/2 }

var unsafeRx = regexp.MustCompile(`[;{}\[\]|\\#]`)

// Clean is a label as map.py's clean: Graph::Easy's special characters to spaces, spaces squeezed, cut at n
// characters with "…" (n <= 0: no cut).
func Clean(s string, n int) string {
	s = strings.Join(strings.FieldsFunc(unsafeRx.ReplaceAllString(s, " "), isPySpace), " ")
	if r := []rune(s); n > 0 && len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

// isPySpace is str.isspace() for one character, what Python's strip() and re's \s use (RE2's \s is ASCII only and
// misses \v). The same as stats' isPySpace: the pure packages don't import each other.
func isPySpace(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == ' ':
		return true
	case r >= 0x1c && r <= 0x1f, r == 0x85, r == 0xa0, r == 0x1680, r >= 0x2000 && r <= 0x200a,
		r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000:
		return true
	}
	return false
}

func width(s string) int { return utf8.RuneCountInString(s) }

// graph is the map's items by layer.
type graph struct {
	layers [][]*item
}

// build lays the map out in layers. Edges that would close a cycle (only in a hand-edited file), self edges,
// duplicates and edges to unknown nodes are not drawn.
func build(m cycle.Map) graph {
	eff := m.Effective()
	byID := map[string]*item{}
	for i, n := range m.Nodes {
		s := eff[n.ID]
		byID[n.ID] = &item{text: cycle.Glyph(s) + " " + Clean(n.Label, 22), status: s, idx: i}
	}
	// longest path, visiting dependents before what they depend on (the reverse work order)
	ord := m.Order()
	placed := map[string]bool{}
	type edge struct{ from, to string }
	var kept []edge
	seen := map[edge]bool{}
	for k := len(ord) - 1; k >= 0; k-- {
		id := ord[k].ID
		it := byID[id]
		for _, e := range m.Edges {
			if e.To != id || e.From == id || !placed[e.From] || seen[edge{e.From, e.To}] {
				continue
			}
			seen[edge{e.From, e.To}] = true
			kept = append(kept, edge{e.From, e.To})
			if l := byID[e.From].layer + 1; l > it.layer {
				it.layer = l
			}
		}
		placed[id] = true
	}
	var g graph
	add := func(it *item) {
		for len(g.layers) <= it.layer {
			g.layers = append(g.layers, nil)
		}
		g.layers[it.layer] = append(g.layers[it.layer], it)
	}
	for _, n := range m.Nodes {
		add(byID[n.ID])
	}
	// keep the edges in the map's order, so dummies come in a stable order
	sort.SliceStable(kept, func(i, j int) bool {
		return edgeIndex(m, kept[i].from, kept[i].to) < edgeIndex(m, kept[j].from, kept[j].to)
	})
	for _, e := range kept {
		a, b := byID[e.from], byID[e.to]
		prev := a
		for l := a.layer + 1; l < b.layer; l++ {
			d := &item{layer: l, idx: len(m.Nodes) + edgeIndex(m, e.from, e.to)}
			add(d)
			link(prev, d)
			prev = d
		}
		link(prev, b)
	}
	g.order()
	return g
}

func edgeIndex(m cycle.Map, from, to string) int {
	for i, e := range m.Edges {
		if e.From == from && e.To == to {
			return i
		}
	}
	return len(m.Edges)
}

func link(a, b *item) {
	a.succs = append(a.succs, b)
	b.preds = append(b.preds, a)
}

func index(l []*item, it *item) int {
	for i, x := range l {
		if x == it {
			return i
		}
	}
	return -1
}

// order sorts each layer to cut crossings: barycenter sweeps down and up, ties by add order.
func (g graph) order() {
	for _, l := range g.layers {
		sort.SliceStable(l, func(i, j int) bool { return l[i].idx < l[j].idx })
	}
	sweep := func(l, ref []*item, nb func(*item) []*item) {
		for i, it := range l {
			it.key = float64(i)
			if ns := nb(it); len(ns) > 0 {
				sum := 0
				for _, n := range ns {
					sum += index(ref, n)
				}
				it.key = float64(sum) / float64(len(ns))
			}
		}
		sort.SliceStable(l, func(i, j int) bool { return l[i].key < l[j].key })
	}
	for range 2 {
		for i := 1; i < len(g.layers); i++ {
			sweep(g.layers[i], g.layers[i-1], func(it *item) []*item { return it.preds })
		}
		for i := len(g.layers) - 2; i >= 0; i-- {
			sweep(g.layers[i], g.layers[i+1], func(it *item) []*item { return it.succs })
		}
	}
}

// place sets the cross positions: the mean of the neighbours' centers, packed with a gap, down then up.
func (g graph) place(gap int) {
	pack := func(l []*item, want func(*item) (int, bool)) {
		next := 0
		for i, it := range l {
			p, ok := want(it)
			if !ok {
				p = next
				if i == 0 {
					p = it.pos
				}
			}
			if i > 0 && p < next {
				p = next
			}
			it.pos = p
			next = p + it.ext + gap
		}
	}
	mean := func(ns []*item, it *item) (int, bool) {
		if len(ns) == 0 {
			return 0, false
		}
		sum := 0
		for _, n := range ns {
			sum += n.center()
		}
		return (2*sum+len(ns))/(2*len(ns)) - it.ext/2, true
	}
	for i, l := range g.layers {
		if i == 0 {
			pack(l, func(*item) (int, bool) { return 0, false })
			continue
		}
		pack(l, func(it *item) (int, bool) { return mean(it.preds, it) })
	}
	for i := len(g.layers) - 2; i >= 0; i-- {
		pack(g.layers[i], func(it *item) (int, bool) {
			if p, ok := mean(it.succs, it); ok {
				return p, true
			}
			return it.pos, true
		})
	}
	lo := g.layers[0][0].pos
	for _, l := range g.layers {
		for _, it := range l {
			lo = min(lo, it.pos)
		}
	}
	for _, l := range g.layers {
		for _, it := range l {
			it.pos -= lo
		}
	}
}
