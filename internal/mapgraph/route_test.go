package mapgraph

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

// randomMap is a DAG of n nodes with labels of mixed widths; an edge only from a lower to a higher index.
func randomMap(r *rand.Rand, n int, density float64) cycle.Map {
	var m cycle.Map
	for i := range n {
		m.Nodes = append(m.Nodes, node(fmt.Sprintf("n%d", i), strings.Repeat("x", 1+r.Intn(14)), cycle.NodeStatuses[r.Intn(len(cycle.NodeStatuses))]))
	}
	for i := range n {
		for j := i + 1; j < n; j++ {
			if r.Float64() < density {
				m.Edges = append(m.Edges, cycle.Edge{From: m.Nodes[i].ID, To: m.Nodes[j].ID})
			}
		}
	}
	return m
}

// TestRoutesNeverShareARow: in every gap, no two links run along the same stretch of a row or column, unless they
// leave the same source (a split) or reach the same target (a merge): otherwise two links would read as one line.
func TestRoutesNeverShareARow(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	maps := []cycle.Map{maps["swap"]}
	for range 3000 {
		maps = append(maps, randomMap(r, 2+r.Intn(9), 0.15+r.Float64()*0.4))
	}
	for k, m := range maps {
		for _, flow := range []Flow{East, South} {
			g := build(m)
			if len(g.layers) == 0 {
				continue
			}
			ge := g.lay(flow)
			for i := range len(g.layers) - 1 {
				g0, g1 := ge.gap(i)
				segs := routes(ge.links[i], flow, ge.start[i], ge.thick[i], g0, g1)
				for x, p := range segs {
					for _, q := range segs[x+1:] {
						if p.link == q.link || p.cross != q.cross || p.at != q.at || max(p.a, p.b) < min(q.a, q.b) || max(q.a, q.b) < min(p.a, p.b) {
							continue
						}
						if p.starts && q.starts && p.link.from == q.link.from || p.ends && q.ends && p.link.to == q.link.to {
							continue
						}
						t.Fatalf("map %d flow %d gap %d: %+v and %+v overlap\n%s\n%+v", k, flow, i, p, q, strings.Join(g.draw(flow, nil), "\n"), m)
					}
				}
			}
		}
	}
}
