// Package boardview is `board`: the live board of an epic (or of every epic), its columns from Azure/GitHub only
// (board.StatusRow.Column). Live agents, parking and the cycle stage never move a card: "parked" is a dim tag, the
// cycle stage a dim tag toggled with c. Ported from task/board.sh (dotfiles).
package boardview

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// Columns are the board's columns, in order; Short their names in a narrow pane.
var (
	Columns = []string{"planned", "in progress", "review", "test", "done"}
	Short   = []string{"plan", "prog", "rev", "test", "done"}
)

// Card is one task on the board, its fields as the frame shows them.
type Card struct {
	Col                          int
	ID, Roles, Idle, Extra, Next string
}

// Prepared is a refresh's slow part, done off screen: the cards and the header's counts.
type Prepared struct {
	Cards              []Card
	Open, Total, Stale int
}

var stalePR = regexp.MustCompile(`: gh (failed|blocked)| · stale `)

// idle is a duration as the cards show it. Ported from board_prepare's def d.
func idle(s int64) string {
	switch {
	case s >= 172800:
		return fmt.Sprintf("%dd", s/86400)
	case s >= 3600:
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dm", s/60)
}

func clean(s string) string { return strings.NewReplacer("\x1f", " ", "\n", " ").Replace(s) }

// Prepare turns status rows into cards; cycle adds the cycle stage tag. Ported from board_prepare (task/board.sh).
func Prepare(rows []board.StatusRow, cycle bool) Prepared {
	p := Prepared{Total: len(rows)}
	for _, r := range rows {
		if r.Open {
			p.Open++
		}
		for _, l := range r.PRs {
			if stalePR.MatchString(l) {
				p.Stale++
				break
			}
		}
		col := -1
		for i, c := range Columns {
			if c == r.Column {
				col = i
			}
		}
		var roles []string
		for _, kv := range [][2]string{{"impl", r.Roles.Implementer}, {"test", r.Roles.Tester}, {"revi", r.Roles.Reviewer}} {
			if kv[1] != "" {
				roles = append(roles, kv[0]+":"+kv[1])
			}
		}
		var extra []string
		if r.Status == "done" {
			extra = append(extra, "done")
		}
		if r.Parked != "" {
			extra = append(extra, "parked")
		}
		if r.Open {
			extra = append(extra, "open")
		}
		if r.State != "" {
			extra = append(extra, "["+r.State+"]")
		}
		if cycle {
			st := "not set"
			if r.Stage != nil && *r.Stage != "" {
				st = *r.Stage
			}
			if r.Rounds > 0 {
				st += fmt.Sprintf(" r%d", r.Rounds)
			}
			extra = append(extra, "cycle "+st)
		}
		next := r.Next
		if next == "" {
			next = "⚠ no Next step"
		}
		p.Cards = append(p.Cards, Card{Col: col, ID: clean(r.ID), Roles: clean(strings.Join(roles, " ")),
			Idle: "idle " + idle(r.IdleS), Extra: clean(strings.Join(extra, " ")), Next: clean(next)})
	}
	return p
}

// IDs are the task ids of column c, in order.
func (p Prepared) IDs(c int) []string {
	var out []string
	for _, k := range p.Cards {
		if k.Col == c {
			out = append(out, k.ID)
		}
	}
	return out
}

// ColumnOf is the column a task is in (-1 when it is not on the board).
func (p Prepared) ColumnOf(id string) int {
	for _, k := range p.Cards {
		if k.ID == id {
			return k.Col
		}
	}
	return -1
}

// Role states by color, one token per role: working green bold, blocked red bold (needs the user), done teal,
// idle / unknown grey. Narrow panes use one letter and a glyph (i● t· r! i✓).
const (
	roleWorking = "\033[1;38;2;152;195;121m"
	roleBlocked = "\033[1;38;2;244;71;71m"
	roleDone    = "\033[38;2;86;182;194m"
	roleIdle    = "\033[38;2;107;107;107m"
)

// roleTokens is the roles as the card shows them. Ported from board_role_tokens.
func roleTokens(roles string, narrow bool) string {
	if !narrow {
		return roles
	}
	var out []string
	for _, t := range strings.Fields(roles) {
		r, st, _ := strings.Cut(t, ":")
		g := "·"
		switch st {
		case "working":
			g = "●"
		case "blocked":
			g = "!"
		case "done":
			g = "✓"
		}
		out = append(out, string([]rune(r)[:1])+g)
	}
	return strings.Join(out, " ")
}

// colorRoles colors the role tokens of a cut line (after cutting, so widths stay right). Ported from
// board_color_roles; the reviewer's token (revi:) is colored too.
func colorRoles(s string) string {
	for _, r := range []string{"impl", "test", "revi"} {
		for _, st := range []string{"working", "blocked", "done", "idle", "unknown"} {
			col := roleIdle
			switch st {
			case "working":
				col = roleWorking
			case "blocked":
				col = roleBlocked
			case "done":
				col = roleDone
			}
			tok := r + ":" + st
			s = strings.ReplaceAll(s, tok, col+tok+tui.Reset+roleIdle)
		}
		for _, g := range [][2]string{{"●", roleWorking}, {"!", roleBlocked}, {"✓", roleDone}, {"·", roleIdle}} {
			tok := r[:1] + g[0]
			s = strings.ReplaceAll(s, " "+tok, " "+g[1]+tok+tui.Reset+roleIdle)
		}
	}
	return s
}

// Opts is what a frame shows besides the cards.
type Opts struct {
	Title   string // the epic's label, or "all epics"
	Account string // "personal" or the work account's name; "" for all epics
	Sel     string // the selected task
	Msg     string // the footer's message ("" : the key hints)
	Clock   string // HH:MM
	WIP     int    // TASK_WIP_LIMIT
	Cols    int
	Lines   int
}

// Footer is the key hints the footer shows when there is no message.
const Footer = "enter open · y advance · s stage · p park · a ask · z undo · ? help · q quit"

type cell struct{ style, text string }

// Frame is the whole board: Lines lines, each ending with clear-to-end-of-line. Ported from board_frame.
func Frame(p Prepared, o Opts) string {
	const roles = "@roles"
	ncol := len(Columns)
	W := (o.Cols - 1) / ncol
	if W < 6 {
		W = 6
	}
	cells := make([][]cell, ncol)
	maxn := 0
	for _, k := range p.Cards {
		if k.Col < 0 || k.ID == "" {
			continue
		}
		st, mark := tui.Cyan, " "
		if k.ID == o.Sel {
			st, mark = tui.Inverse+tui.Cyan, "▌"
		}
		rt := roleTokens(k.Roles, W < 18)
		second := "  "
		if rt != "" {
			second += rt + " · "
		}
		second += k.Idle
		if k.Extra != "" {
			second += " · " + k.Extra
		}
		cells[k.Col] = append(cells[k.Col], cell{st, mark + k.ID}, cell{roles, second}, cell{tui.Dim, "  " + k.Next}, cell{})
		if n := len(cells[k.Col]); n > maxn {
			maxn = n
		}
	}
	var L []string
	stale := ""
	if p.Stale > 0 {
		stale = fmt.Sprintf(" · PRs stale for %d (VPN?)", p.Stale)
	}
	acct := ""
	if o.Account != "" {
		acct = o.Account + " · "
	}
	cut := tui.Cut(fmt.Sprintf("%s  %s%s · WIP %d/%d · %d tasks%s", o.Title, acct, o.Clock, p.Open, o.WIP, p.Total, stale), o.Cols-1)
	head, rest := cut, cut
	if i := strings.Index(cut, "  "); i >= 0 {
		head, rest = cut[:i], cut[i+2:]
	}
	line := tui.Bold + tui.Cyan + head + tui.Reset + tui.Dim + "  " + rest + tui.Reset + tui.EL
	if o.Account != "" { // the account cue: work amber, personal teal (spec §7)
		ac := tui.Amber
		if o.Account == "personal" {
			ac = tui.Teal
		}
		line = strings.Replace(line, "  "+o.Account+" · ", "  "+ac+o.Account+tui.Reset+tui.Dim+" · ", 1)
	}
	L = append(L, line, tui.EL)
	line = ""
	for c := 0; c < ncol; c++ {
		n := len(cells[c]) / 4
		var name string
		switch {
		case W >= 18:
			name = fmt.Sprintf("%s (%d)", Columns[c], n)
		case W >= 10:
			name = fmt.Sprintf("%s (%d)", Short[c], n)
		default:
			name = fmt.Sprintf("%s %d", Short[c], n)
		}
		line += tui.Bold + tui.Cut(name, W) + tui.Reset
	}
	L = append(L, line+tui.EL)
	sep := tui.Dim + strings.Repeat("─", W-1) + " " + tui.Reset
	L = append(L, strings.Repeat(sep, ncol)+tui.EL)
	body := o.Lines - 6 // header 4 lines, footer 1, one spare line
	if maxn > body {
		maxn = body
	}
	for i := 0; i < maxn; i++ {
		line = ""
		for c := 0; c < ncol; c++ {
			var cl cell
			if i < len(cells[c]) {
				cl = cells[c][i]
			}
			t := tui.Cut(cl.text, W-1)
			if cl.style == roles {
				line += roleIdle + colorRoles(t) + tui.Reset + " "
			} else {
				line += cl.style + t + tui.Reset + " "
			}
		}
		L = append(L, line+tui.EL)
	}
	for len(L) < o.Lines-1 {
		L = append(L, tui.EL)
	}
	msg := o.Msg
	if msg == "" {
		msg = Footer
	}
	L = append(L, tui.Dim+tui.Cut(msg, o.Cols-1)+tui.Reset+tui.EL)
	return tui.Lines(L)
}

// JSON is {column: [ids]} with every column present, in the columns' order. Ported from board_json.
func JSON(rows []board.StatusRow) string {
	var b strings.Builder
	b.WriteString("{\n")
	for i, c := range Columns {
		var ids []string
		for _, r := range rows {
			if r.Column == c {
				ids = append(ids, r.ID)
			}
		}
		fmt.Fprintf(&b, "  %q: ", c)
		if len(ids) == 0 {
			b.WriteString("[]")
		} else {
			b.WriteString("[\n")
			for j, id := range ids {
				q, _ := board.JSON(id)
				b.WriteString("    " + strings.TrimSuffix(q, "\n"))
				if j < len(ids)-1 {
					b.WriteString(",")
				}
				b.WriteString("\n")
			}
			b.WriteString("  ]")
		}
		if i < len(Columns)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.String()
}
