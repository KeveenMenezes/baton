package hub

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/KeveenMenezes/baton/internal/tui"
)

const (
	selBG  = "\033[48;2;29;29;29m"
	border = "\033[38;2;51;51;51m"
)

// help is the key list (? in the preview): one key per line, task rows on the left and the rest on the right when
// the preview is 80 columns or more. Ported from hub_help (task/hub.sh).
var helpText = `task rows
enter|open
y|advance: plan, proposal, merged PR
s|set the stage
p|park
a|ask the agent for a stage
z|undo (60 s)
h|stage history
e|edit TASK.md
R|start a role agent
m|move to another epic
L|link to a ticket
x|close
----
epic rows
enter|open
S|sync
C|controller
X|close
|
anywhere
n|new task
N|new epic
A|auto-park
ctrl-a|show done tasks
ctrl-r|refresh the PRs
/|search (esc: back to keys)
?|this help
q|quit`

// Help is the key list at a width.
func Help(cols int) string {
	const H, K, T = "\033[1;38;2;165;121;195m", "\033[1;38;2;41;184;219m", "\033[38;2;182;182;182m"
	const w = 40
	var left, right []string
	var lw []int
	col := false
	for _, l := range strings.Split(helpText, "\n") {
		key, desc, _ := strings.Cut(l, "|")
		if key == "----" {
			if cols >= 2*w {
				col = true
				continue
			}
			key = ""
		}
		var line string
		n := 0
		if desc == "" {
			if key != "" {
				line = H + key + tui.Reset
			}
			n = len([]rune(key))
		} else {
			line = fmt.Sprintf("  %s%-7s%s %s%s%s", K, key, tui.Reset, T, desc, tui.Reset)
			n = 10 + len([]rune(desc))
		}
		if col {
			right = append(right, line)
		} else {
			left, lw = append(left, line), append(lw, n)
		}
	}
	var out []string
	for i := 0; i < len(left) || i < len(right); i++ {
		line := ""
		if i < len(left) {
			line = left[i]
		}
		if i < len(right) && right[i] != "" {
			pad := w
			if i < len(lw) {
				pad -= lw[i]
			}
			line += strings.Repeat(" ", max(0, pad)) + right[i]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n") + "\n"
}

func cut(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "") + tui.Reset
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// Frame is the hub as it is now: the list on the left (prompt, count, header, rows), the preview on the right.
func (m *Model) Frame() string {
	if m.out != "" {
		var out []string
		for _, l := range strings.Split(strings.TrimRight(m.out, "\n"), "\n") {
			if m.outErr && m.Cols > 0 { // the cause may be at the end of a long line
				out = append(out, strings.Split(ansi.Wrap(l, m.Cols, ""), "\n")...)
				continue
			}
			out = append(out, cut(l, m.Cols))
		}
		out = append(out, "", tui.Dim+"enter to go back"+tui.Reset)
		if len(out) > m.Lines {
			out = out[len(out)-m.Lines:]
		}
		return strings.Join(out, "\n")
	}
	m.fix()
	lw := m.Cols
	pw := 0
	if m.showPrev {
		pw = m.previewWidth()
		lw = m.Cols - pw
	}
	left := m.left(lw)
	if pw == 0 {
		return strings.Join(left, "\n")
	}
	var right []string
	switch {
	case m.help:
		right = strings.Split(Help(pw-2), "\n")
	default:
		right = strings.Split(m.preview, "\n")
	}
	out := make([]string, m.Lines)
	for i := range out {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = cut(right[i], pw-2)
		}
		out[i] = pad(l, lw) + border + "│" + tui.Reset + " " + r
	}
	return strings.Join(out, "\n")
}

func (m *Model) left(w int) []string {
	prompt := "  "
	if m.search {
		prompt = "/ "
	}
	v := m.visible()
	out := []string{cut(tui.Cyan+prompt+tui.Reset+m.query, w)}
	info := fmt.Sprintf("  %d/%d", len(v), len(m.rows))
	if !m.loaded {
		info = "  loading…"
	}
	if m.closed {
		info += " (done tasks too)"
	}
	if m.status != "" {
		info = "  " + strings.TrimSpace(tui.Strip(m.status))
	}
	if a := m.ask; a != nil && a.options == nil {
		q := a.q
		if a.input {
			q += a.text + "█"
		} else {
			q += " [y/N] "
		}
		for _, l := range strings.Split(a.pre, "\n") {
			if l != "" {
				out = append(out, cut(l, w))
			}
		}
		return append(out, cut("\033[38;2;255;192;102m"+q+tui.Reset, w))
	}
	color := tui.Dim
	if m.status != "" {
		color = tui.Cyan
		if strings.HasPrefix(m.status, "! ") {
			color = tui.Amber
		}
	}
	out = append(out, cut(color+info+tui.Reset, w))
	header := Header
	if m.Pane != "" {
		header = m.Label + PaneHeader
	}
	out = append(out, cut(tui.Dim+header+tui.Reset, w))
	if a := m.ask; a != nil {
		out = append(out, cut("\033[38;2;255;192;102m"+a.q+tui.Reset, w))
		for i, o := range a.options {
			if a.labels != nil {
				o = a.labels[i]
			}
			if i == a.cur {
				out = append(out, cut(selBG+tui.Cyan+"▌"+tui.Reset+selBG+" "+o+tui.Reset, w))
			} else {
				out = append(out, cut("  "+o, w))
			}
		}
		return out
	}
	h := max(1, m.Lines-len(out))
	top := 0
	if m.cur >= h {
		top = m.cur - h + 1
	}
	for i := top; i < len(v) && i < top+h; i++ {
		if i == m.cur {
			d := strings.ReplaceAll(v[i].Display, tui.Reset, tui.Reset+selBG)
			out = append(out, pad(cut(selBG+tui.Cyan+"▌"+tui.Reset+selBG+d, w-1)+selBG, w-1)+tui.Reset)
		} else {
			out = append(out, cut(" "+v[i].Display, w-1))
		}
	}
	return out
}

// View is the frame on the alternate screen.
func (m *Model) View() tea.View {
	if m.quitting {
		return tea.View{}
	}
	f := m.Frame()
	if f != m.shown {
		m.shown = f
		m.trace("write")
	}
	v := tea.NewView(f)
	v.AltScreen = true
	return v
}

// Selected is the selected row.
func (m *Model) Selected() Row { m.fix(); return m.sel }

// Query is what the search holds.
func (m *Model) Query() string { return m.query }
