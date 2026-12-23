package mapgraph

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

const reset = "\033[0m"

// Colors of the shown statuses (the board's role colors' family).
var colors = map[string]string{
	"planned": "\033[38;2;107;107;107m",
	"doing":   "\033[1;38;2;255;192;102m",
	"done":    "\033[38;2;152;195;121m",
	"failed":  "\033[1;38;2;244;71;71m",
	"blocked": "\033[38;2;198;120;221m",
}

// Options of Render: the pane's size (Lines 0: no limit), a title line, colors on or off.
type Options struct {
	Cols, Lines int
	Title       string
	Color       bool
	Prog        string // the command's name in the empty map's hint ("": baton)
}

var ansiRx = regexp.MustCompile("\033\\[[0-9;]*m")

// Chart is the drawing alone in one flow, without colors (nil for an empty map).
func Chart(m cycle.Map, flow Flow) []string { return build(m).draw(flow, nil) }

// Render is `task map render`: the chart (east, else south, if it fits the pane), the work order and the legend,
// every line cut at the pane's width. Ported from cmd_render (dotfiles task/map.py).
func Render(m cycle.Map, o Options) string {
	rows := o.Lines
	if rows <= 0 {
		rows = 10000
	}
	d, r, pal := "", "", map[string]string{}
	if o.Color {
		d, r, pal = colors["planned"], reset, colors
	}
	var out []string
	if o.Title != "" {
		out = append(out, o.Title)
	}
	if len(m.Nodes) == 0 {
		out = append(out, d+cycle.Named("empty map: the implementer builds it in plan (task map <id> add-node / add-edge)", o.Prog)+r)
		return strings.Join(out, "\n") + "\n"
	}
	var chart []string
	for _, f := range []Flow{East, South} {
		c := build(m).draw(f, pal)
		w := 0
		for _, l := range c {
			w = max(w, width(ansiRx.ReplaceAllString(l, "")))
		}
		if w <= o.Cols && len(c)+2 <= rows {
			chart = c
			break
		}
	}
	if chart == nil {
		out = append(out, d+"(small pane: work order)"+r)
	} else {
		out = append(out, chart...)
	}
	out = append(out, "")
	eff := m.Effective()
	for k, n := range m.Order() {
		s := eff[n.ID]
		g := pal[s] + cycle.Glyph(s) + r
		line := fmt.Sprintf("%2d %s %s", k+1, g, Clean(n.Label, 0))
		if n.Summary != "" {
			line += d + " — " + n.Summary + r
		}
		out = append(out, line)
	}
	var legend []string
	for _, s := range cycle.Shown() {
		legend = append(legend, cycle.Glyph(s)+" "+s)
	}
	out = append(out, d+strings.Join(legend, "  ")+"   A ──> B: A depends on B"+r)
	for i, l := range out {
		if plain := ansiRx.ReplaceAllString(l, ""); width(plain) > o.Cols {
			out[i] = string([]rune(plain)[:max(o.Cols-1, 0)]) + "…"
		}
	}
	return strings.Join(out, "\n") + "\n"
}
