package board

import (
	"strings"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// ListRow is one task as `list --json` prints it (keys in the bash order).
type ListRow struct {
	ID        string   `json:"id"`
	Ticket    string   `json:"ticket"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Label     string   `json:"label"`
	WSLabel   string   `json:"wslabel"`
	Dir       string   `json:"dir"`
	Space     string   `json:"space"`
	Epic      string   `json:"epic"`
	Next      string   `json:"next"`
	Repos     []string `json:"repos"`
	Tab       *string  `json:"tab"`
	Workspace *string  `json:"workspace"`
	Open      bool     `json:"open"`
	Parked    string   `json:"parked"`
	Roles     Roles    `json:"roles"`
	Agents    *string  `json:"agents"`
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// List is the rows of `list`: every task given (the caller filters active ones), sorted by space, epic and id.
// Ported from cmd_list (dotfiles bin/task).
func List(tasks []Task, snap mux.Snapshot) []ListRow {
	rows := make([]ListRow, 0, len(tasks))
	for _, t := range tasks {
		label, wsl := Label(t.ID), WSLabel(t.ID)
		var tab *mux.Tab
		for i := range snap.Tabs {
			if snap.Tabs[i].Label == label {
				tab = &snap.Tabs[i]
				break
			}
		}
		var ws *mux.Workspace
		for i := range snap.Workspaces {
			if taskWS(snap.Workspaces[i], label, wsl) {
				ws = &snap.Workspaces[i]
				break
			}
		}
		r := ListRow{
			ID: t.ID, Ticket: t.FM("ticket"), Title: t.FM("title"), Status: t.FM("status"), Label: label,
			WSLabel: wsl, Dir: t.Dir, Space: t.Space, Epic: t.FM("epic"), Next: t.Next, Repos: t.Repos,
			Open: tab != nil || ws != nil, Parked: t.FM("parked"), Roles: roles(t, snap, true),
		}
		if r.Repos == nil {
			r.Repos = []string{}
		}
		if tab != nil {
			r.Tab, r.Agents = ptr(tab.ID), ptr(tab.AgentStatus)
		}
		switch {
		case ws != nil && ws.ID != "":
			r.Workspace = ptr(ws.ID)
		case tab != nil:
			r.Workspace = ptr(tab.WorkspaceID)
		}
		rows = append(rows, r)
	}
	sortRows(rows, func(r ListRow) [3]string { return [3]string{r.Space, r.Epic, r.ID} })
	return rows
}

// ListText is `list` without --json: open/parked mark, epic, id, role statuses and title, in columns.
// Ported from cmd_list (dotfiles bin/task).
func ListText(rows []ListRow) string {
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		mark := "○"
		switch {
		case r.Open:
			mark = "●"
		case r.Parked != "":
			mark = "◌"
		}
		var rs []string
		for _, kv := range r.Roles.entries(false) {
			rs = append(rs, cut(kv[0], 4)+":"+kv[1])
		}
		role := strings.Join(rs, " ")
		if role == "" {
			role = "-"
		}
		table = append(table, []string{mark, r.Epic, r.ID, role, r.Title})
	}
	return Columns(table)
}

// Columns is `column -t -s $'\t'` as macOS has it: empty fields dropped (runs of tabs are one separator), each
// column but the last padded to its widest cell plus two spaces (width in characters).
func Columns(table [][]string) string {
	var cells [][]string
	var width []int
	for _, row := range table {
		var c []string
		for _, f := range row {
			if f != "" && !strings.Contains(f, "\t") {
				c = append(c, f)
			} else if f != "" { // a tab inside a field splits it, as column would
				for _, p := range strings.Split(f, "\t") {
					if p != "" {
						c = append(c, p)
					}
				}
			}
		}
		for i, f := range c {
			if i >= len(width) {
				width = append(width, 0)
			}
			if n := utf8.RuneCountInString(f); n > width[i] {
				width[i] = n
			}
		}
		cells = append(cells, c)
	}
	var b strings.Builder
	for _, c := range cells {
		for i, f := range c {
			b.WriteString(f)
			if i < len(c)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-utf8.RuneCountInString(f)+2))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
