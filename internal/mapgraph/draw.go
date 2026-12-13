package mapgraph

import (
	"sort"
	"strings"
)

// Line bits of a canvas cell, on the screen axes.
const (
	up uint8 = 1 << iota
	down
	left
	right
)

var lineRune = map[uint8]rune{
	left: '─', right: '─', left | right: '─', up: '│', down: '│', up | down: '│',
	down | right: '┌', down | left: '┐', up | right: '└', up | left: '┘',
	up | down | right: '├', up | down | left: '┤', left | right | down: '┬', left | right | up: '┴',
	up | down | left | right: '┼',
}

type cell struct {
	ch    rune
	bits  uint8
	color string
}

// canvas holds cells by main and cross position; flow maps them to the screen.
type canvas struct {
	flow  Flow
	cells map[[2]int]*cell
	w, h  int
}

func (c *canvas) at(m, x int) *cell {
	p := [2]int{m, x} // screen x, y
	if c.flow == South {
		p = [2]int{x, m}
	}
	cl := c.cells[p]
	if cl == nil {
		cl = &cell{}
		c.cells[p] = cl
		c.w, c.h = max(c.w, p[0]+1), max(c.h, p[1]+1)
	}
	return cl
}

// bits on the abstract axes: along the main axis (back, forward) and the cross axis (back, forward).
func (c *canvas) mBits(back, fwd bool) uint8 {
	var b uint8
	if c.flow == East {
		if back {
			b |= left
		}
		if fwd {
			b |= right
		}
		return b
	}
	if back {
		b |= up
	}
	if fwd {
		b |= down
	}
	return b
}

func (c *canvas) xBits(back, fwd bool) uint8 {
	if c.flow == East {
		c.flow = South
		b := c.mBits(back, fwd)
		c.flow = East
		return b
	}
	c.flow = East
	b := c.mBits(back, fwd)
	c.flow = South
	return b
}

// mLine draws along the main axis from a to b (a <= b) on cross row x; open says whether the ends go on.
func (c *canvas) mLine(x, a, b int, openA, openB bool) {
	for m := a; m <= b; m++ {
		c.at(m, x).bits |= c.mBits(m > a || openA, m < b || openB)
	}
}

// xLine draws along the cross axis from a to b (either order) at main position m, ends included.
func (c *canvas) xLine(m, a, b int) {
	if a > b {
		a, b = b, a
	}
	for x := a; x <= b; x++ {
		c.at(m, x).bits |= c.xBits(x > a, x < b)
	}
}

func (c *canvas) text(sx, sy int, s, color string) {
	for i, r := range []rune(s) {
		p := [2]int{sx + i, sy}
		cl := c.cells[p]
		if cl == nil {
			cl = &cell{}
			c.cells[p] = cl
		}
		cl.ch, cl.color = r, color
		c.w, c.h = max(c.w, p[0]+1), max(c.h, p[1]+1)
	}
}

// box draws a box with its top left corner on screen (sx, sy); the label is painted with color.
func (c *canvas) box(sx, sy int, label, color string) {
	in := width(label) + 2
	c.text(sx, sy, "┌"+strings.Repeat("─", in)+"┐", "")
	c.text(sx, sy+1, "│ ", "")
	c.text(sx+2, sy+1, label, color)
	c.text(sx+2+width(label), sy+1, " │", "")
	c.text(sx, sy+2, "└"+strings.Repeat("─", in)+"┘", "")
}

func (c *canvas) lines() []string {
	out := make([]string, c.h)
	for y := 0; y < c.h; y++ {
		var b strings.Builder
		cur := ""
		end := 0 // trailing spaces are dropped
		for x := 0; x < c.w; x++ {
			cl := c.cells[[2]int{x, y}]
			r, col := ' ', ""
			if cl != nil {
				col = cl.color
				switch {
				case cl.ch != 0:
					r = cl.ch
				case cl.bits != 0:
					r = lineRune[cl.bits]
				}
			}
			if col != cur {
				if cur != "" {
					b.WriteString(reset)
				}
				b.WriteString(col)
				cur = col
			}
			b.WriteRune(r)
			if r != ' ' || col != "" {
				end = b.Len()
			}
		}
		if cur != "" {
			b.WriteString(reset)
			end = b.Len()
		}
		out[y] = b.String()[:end]
	}
	return out
}

type gapLink struct {
	from, to *item
	ch       int // channel offset in the gap (bent links)
}

// draw lays out and draws the graph in one flow; colors maps a status to its color ("" for none).
func (g graph) draw(flow Flow, colors map[string]string) []string {
	if len(g.layers) == 0 {
		return nil
	}
	gap := 1
	for _, l := range g.layers {
		for _, it := range l {
			switch {
			case it.dummy():
				it.ext = 1
			case flow == East:
				it.ext = 3
			default:
				it.ext = width(it.text) + 4
			}
		}
	}
	if flow == South {
		gap = 2
	}
	g.place(gap)
	// main extent of each layer, then the gaps
	thick := make([]int, len(g.layers))
	for i, l := range g.layers {
		for _, it := range l {
			switch {
			case it.dummy():
			case flow == East:
				thick[i] = max(thick[i], width(it.text)+4)
			default:
				thick[i] = 3
			}
		}
	}
	links := make([][]*gapLink, len(g.layers))
	gaps := make([]int, len(g.layers))
	for i, l := range g.layers[:len(g.layers)-1] {
		var bent []*gapLink
		for _, a := range l {
			for _, b := range a.succs {
				gl := &gapLink{from: a, to: b}
				links[i] = append(links[i], gl)
				if a.center() != b.center() {
					bent = append(bent, gl)
				}
			}
		}
		channels(bent)
		gaps[i] = max(3, 2*len(bent)+2)
	}
	start := make([]int, len(g.layers))
	for i := 1; i < len(g.layers); i++ {
		start[i] = start[i-1] + thick[i-1] + gaps[i-1]
	}
	cv := &canvas{flow: flow, cells: map[[2]int]*cell{}}
	arrow := '>'
	if flow == South {
		arrow = 'v'
	}
	for i, l := range g.layers {
		for _, it := range l {
			switch {
			case it.dummy():
				cv.mLine(it.center(), start[i], start[i]+thick[i]-1, true, true)
			case flow == East:
				cv.box(start[i], it.pos, it.text, colors[it.status])
			default:
				cv.box(it.pos, start[i], it.text, colors[it.status])
			}
		}
		if i == len(g.layers)-1 {
			continue
		}
		g0, g1 := start[i]+thick[i], start[i+1]-1
		for _, gl := range links[i] {
			a, b := gl.from, gl.to
			sm := start[i] + thick[i]
			if !a.dummy() {
				sm = start[i] + 3
				if flow == East {
					sm = start[i] + width(a.text) + 4
				}
			}
			s, t := a.center(), b.center()
			end, open := g1, true
			if !b.dummy() {
				end, open = g1-1, false
				*cv.at(g1, t) = cell{ch: arrow}
			}
			if s == t {
				cv.mLine(s, sm, end, false, open)
				continue
			}
			c := g0 + gl.ch
			cv.mLine(s, sm, c, false, false)
			cv.xLine(c, s, t)
			cv.mLine(t, c, end, false, open)
		}
	}
	return cv.lines()
}

// channels gives each bent link its own channel (offsets 1, 3, 5…). A link whose start row is another's end row
// takes the channel before it, so their lines do not run into each other; otherwise by start, then end row.
func channels(bent []*gapLink) {
	sort.SliceStable(bent, func(i, j int) bool {
		a, b := bent[i], bent[j]
		if a.from.center() != b.from.center() {
			return a.from.center() < b.from.center()
		}
		return a.to.center() < b.to.center()
	})
	before := func(e, f *gapLink) bool { return e.from.center() == f.to.center() && e.from != f.to }
	var out []*gapLink
	done := map[*gapLink]bool{}
	for len(out) < len(bent) {
		pick := -1
		for i, e := range bent {
			if done[e] {
				continue
			}
			free := true
			for _, f := range bent {
				if !done[f] && f != e && before(f, e) {
					free = false
					break
				}
			}
			if free {
				pick = i
				break
			}
		}
		if pick < 0 { // a cycle of constraints: take the first left
			for i, e := range bent {
				if !done[e] {
					pick = i
					break
				}
			}
		}
		done[bent[pick]] = true
		out = append(out, bent[pick])
	}
	for k, e := range out {
		e.ch = 2*k + 1
	}
}
