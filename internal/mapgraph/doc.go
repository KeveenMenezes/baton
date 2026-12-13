// Package mapgraph draws a task's change map (cycle.Map) as text: a layered drawing of the dependency graph in
// box-drawing characters, the work order and the legend. It is pure (text in, text out) and needs no graph-easy:
// the bash task drew the chart with Graph::Easy (dotfiles task/map.py, render); this is a native layout, so the
// chart is not the same drawing, but the work order, legend, colors, width cut and the fall back to the work
// order on a small pane are.
//
// Layout (a small Sugiyama): layers by longest path along the edges (A ──> B puts B one layer after A); a dummy
// item in each layer an edge skips; layer order by barycenter sweeps; cross positions by the mean of the
// neighbours; between two layers each bent edge gets its own channel, and an edge that swaps rows with another
// reaches its row through a jog (a second channel after the others), so two edges never run along the same stretch
// of a row. Flow East draws layers as columns, South as rows.
package mapgraph
