// Package hub is the task hub (ctrl+a T t = `task pick`): every task and epic in one list, grouped by epic (or by
// Azure/GitHub column), "needs you" first, the project and zoxide folders last; a preview of the selected row and
// a key for every action. `hub --pane <epic>` is the always-open hub of an epic's control tab. Ported from
// task/hub.sh (dotfiles); the actions run through tui.Actions (baton, or the bash task for what it still owns).
package hub

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// Row is one line of the hub: its kind (task, epic, col, new, dir), its key (the id, the column, the folder) and
// what it shows.
type Row struct{ Kind, Key, Display string }

// Epic is an epic as the hub lists it (epic_list --json): its id, its label and whether its control workspace is up.
type Epic struct {
	ID, Label string
	Workspace bool
}

// Opts is what the rows depend on besides the tasks.
type Opts struct {
	Column bool   // by Azure/GitHub column (the pane) instead of by epic
	Closed bool   // done tasks too (ctrl-a)
	Only   string // one epic's tasks (the pane)
	Epics  []Epic // every epic, in epic_list's order
}

const (
	cY  = "\033[1;38;2;255;192;102m"
	cG  = "\033[1;38;2;152;195;121m"
	cRB = "\033[1;38;2;244;71;71m"
)

// Columns are the board's columns, in order.
var Columns = []string{"planned", "in progress", "review", "test", "done"}

func needs(r board.StatusRow) string {
	var out []string
	if r.Needs != "" {
		out = append(out, r.Needs)
	}
	if hasRole(r, "blocked") {
		out = append(out, "blocked agent")
	}
	return strings.Join(out, ", ")
}

func roles(r board.StatusRow) [][2]string {
	var out [][2]string
	for _, kv := range [][2]string{{"implementer", r.Roles.Implementer}, {"tester", r.Roles.Tester}, {"reviewer", r.Roles.Reviewer}} {
		if kv[1] != "" {
			out = append(out, kv)
		}
	}
	return out
}

func hasRole(r board.StatusRow, v string) bool {
	for _, kv := range roles(r) {
		if kv[1] == v {
			return true
		}
	}
	return false
}

// rank orders a group: needs you, an agent working, open, the rest, parked, done.
func rank(r board.StatusRow) int {
	switch {
	case needs(r) != "":
		return 0
	case hasRole(r, "working"):
		return 1
	case r.Open:
		return 2
	case r.Parked != "":
		return 4
	case r.Status == "done":
		return 5
	}
	return 3
}

var (
	unknownRx = regexp.MustCompile(`: \?|gh (failed|blocked)`)
	numRx     = regexp.MustCompile(`#([0-9]+)`)
)

// badge is the upstream state and the PRs in short: "Active #12 review".
func badge(r board.StatusRow) string {
	var out []string
	if r.State != "" {
		out = append(out, r.State)
	}
	for _, p := range r.PRs {
		if unknownRx.MatchString(p) {
			out = append(out, "?")
			continue
		}
		b := "#"
		if m := numRx.FindStringSubmatch(p); m != nil {
			b += m[1]
		}
		switch {
		case strings.Contains(p, "merged"):
			b += " merged"
		case strings.Contains(p, "✗"):
			b += " ✗"
		case strings.Contains(p, "awaiting review"):
			b += " review"
		case strings.Contains(p, "approved"):
			b += " ok"
		case strings.Contains(p, "✓"):
			b += " ✓"
		}
		out = append(out, b)
	}
	return strings.Join(out, " ")
}

// StageTag is the stage in the visual vocabulary (task/visual.sh): the bar in its color, then the name.
func StageTag(stage string) string {
	rgb := map[string]string{"build": "41;184;219", "check": "255;192;102", "ship": "152;195;121", "paused": "107;107;107"}[stage]
	if rgb == "" {
		rgb = "51;51;51"
	}
	name := stage
	if stage == "" {
		name = tui.Dim + "—"
	}
	return "\033[38;2;" + rgb + "m▮" + name + tui.Reset
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func head(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func taskRow(r board.StatusRow) Row {
	var b strings.Builder
	b.WriteString("   ")
	switch {
	case r.Open:
		b.WriteString(tui.Cyan + "●")
	case r.Parked != "":
		b.WriteString(tui.Dim + "◌")
	default:
		b.WriteString(tui.Dim + "○")
	}
	b.WriteString(tui.Reset + " " + r.ID + "  " + StageTag(str(r.Stage)))
	if a := str(r.Accept); a != "" {
		c := tui.Dim
		if n, m, _ := strings.Cut(a, "/"); n == m {
			c = cG
		}
		b.WriteString(" " + c + a + " passing" + tui.Reset)
	}
	if n := needs(r); n != "" {
		b.WriteString("  " + cY + "⚑ " + n + tui.Reset)
	}
	for _, kv := range roles(r) {
		c := tui.Dim
		switch kv[1] {
		case "blocked":
			c = cRB
		case "working":
			c = cG
		}
		b.WriteString(" " + c + head(kv[0], 4) + ":" + kv[1] + tui.Reset)
	}
	if bd := badge(r); bd != "" {
		b.WriteString("  " + tui.Dim + "[" + bd + "]" + tui.Reset)
	}
	b.WriteString("  " + tui.Dim + head(r.Next, 90) + tui.Reset)
	return Row{"task", r.ID, b.String()}
}

func byRank(rows []board.StatusRow) []board.StatusRow {
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b board.StatusRow) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func epicMark(ws bool) string {
	if ws {
		return tui.Cyan + "▣"
	}
	return tui.Dim + "□"
}

// Rows is the hub's task, epic and column rows. Ported from hub_lines (task/hub.sh); an epic with nothing listed
// gets its row once, after the groups (the jq printed them after every group).
func Rows(all []board.StatusRow, o Opts) []Row {
	var rows []board.StatusRow
	for _, r := range all {
		if (o.Closed || r.Status != "done") && (o.Only == "" || r.Epic == o.Only) {
			rows = append(rows, r)
		}
	}
	var out []Row
	if o.Column {
		for _, c := range Columns {
			var g []board.StatusRow
			for _, r := range rows {
				if r.Column == c {
					g = append(g, r)
				}
			}
			out = append(out, Row{"col", c, tui.Cyan + "▸ " + c + tui.Reset + tui.Dim + "  (" + strconv.Itoa(len(g)) + ")" + tui.Reset})
			for _, r := range byRank(g) {
				out = append(out, taskRow(r))
			}
		}
		return out
	}
	groups := map[string][]board.StatusRow{}
	var ids []string
	for _, r := range rows {
		if _, ok := groups[r.Epic]; !ok {
			ids = append(ids, r.Epic)
		}
		groups[r.Epic] = append(groups[r.Epic], r)
	}
	slices.Sort(ids)
	best := func(id string) int {
		m := 9
		for _, r := range groups[id] {
			m = min(m, rank(r))
		}
		return m
	}
	slices.SortStableFunc(ids, func(a, b string) int { return best(a) - best(b) })
	for _, id := range ids {
		g := groups[id]
		x := Epic{ID: id, Label: id}
		for _, e := range o.Epics {
			if e.ID == id {
				x = e
				break
			}
		}
		nn := 0
		for _, r := range g {
			if needs(r) != "" {
				nn++
			}
		}
		info := strconv.Itoa(len(g)) + " tasks"
		if nn > 0 {
			info += ", " + strconv.Itoa(nn) + " need you"
		}
		out = append(out, Row{"epic", id, epicMark(x.Workspace) + tui.Reset + " " + tui.Cyan + x.Label + tui.Reset + tui.Dim + "  (" + info + ")" + tui.Reset})
		for _, r := range byRank(g) {
			out = append(out, taskRow(r))
		}
	}
	if o.Only == "" && len(ids) > 0 {
		for _, e := range o.Epics {
			if _, ok := groups[e.ID]; !ok {
				out = append(out, Row{"epic", e.ID, epicMark(e.Workspace) + tui.Reset + " " + tui.Cyan + e.Label + tui.Reset + tui.Dim + "  (no task listed)" + tui.Reset})
			}
		}
	}
	return out
}

// Dirs is the hub's last rows: a new task, then the repositories of the project folders (projects: every
// <folder>/<name> holding a .git folder, in order) and the zoxide folders (at most 40) that are not one of them, not
// under a task root and not home. Ported from pick_lines_dirs (dotfiles bin/task).
func Dirs(projects, zoxide, roots []string, home string) []Row {
	out := []Row{{"new", "-", tui.Cyan + "+ new task" + tui.Reset}}
	seen := map[string]bool{}
	tilde := func(p string) string {
		if home != "" && strings.HasPrefix(p, home) {
			return "~" + p[len(home):]
		}
		return p
	}
	for _, p := range projects {
		seen[p] = true
		out = append(out, Row{"dir", p, tui.Cyan + "◆" + tui.Reset + " " + p[strings.LastIndex(p, "/")+1:] + "  " + tui.Dim + tilde(p) + tui.Reset})
	}
	if len(zoxide) > 40 {
		zoxide = zoxide[:40]
	}
next:
	for _, p := range zoxide {
		if p == home || seen[p] {
			continue
		}
		for _, r := range roots {
			if r != "" && strings.HasPrefix(p, r) {
				continue next
			}
		}
		out = append(out, Row{"dir", p, tui.Dim + "·" + tui.Reset + " " + tilde(p)})
	}
	return out
}

var tsv = strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r")

// Text is the rows as `hub --lines` prints them: kind TAB key TAB display (jq's @tsv).
func Text(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(tsv.Replace(r.Kind) + "\t" + tsv.Replace(r.Key) + "\t" + tsv.Replace(r.Display) + "\n")
	}
	return b.String()
}
