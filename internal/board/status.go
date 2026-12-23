package board

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// StatusRow is one task as `status --json` prints it (keys in the bash order). Wts (the worktrees) is only set
// while the PR lines are being looked up; the JSON output never carries it with --pr.
type StatusRow struct {
	ID        string   `json:"id"`
	Epic      string   `json:"epic"`
	Space     string   `json:"space"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	Next      string   `json:"next"`
	Status    string   `json:"status"`
	Parked    string   `json:"parked"`
	IdleS     int64    `json:"idle_s"`
	Open      bool     `json:"open"`
	Roles     Roles    `json:"roles"`
	Source    string   `json:"source"`
	Labels    string   `json:"labels"`
	Assignees string   `json:"assignees"`
	Stage     *string  `json:"stage"`
	Rounds    int      `json:"rounds"`
	Accept    *string  `json:"accept"`
	Needs     string   `json:"needs"`
	PRs       []string `json:"prs"`
	PRReview  bool     `json:"pr_review"`
	PRDraft   bool     `json:"pr_draft"`
	PRMerged  bool     `json:"pr_merged"`
	Column    string   `json:"column"`
	Wts       []string `json:"wts,omitempty"`
}

// Status is the rows of `status`, sorted by space, epic and id; status is the task's status already normalized
// by Active. Ported from cmd_status (dotfiles task/epic.sh).
func Status(tasks []Task, snap mux.Snapshot) []StatusRow {
	rows := make([]StatusRow, 0, len(tasks))
	for _, t := range tasks {
		label, wsl := Label(t.ID), WSLabel(t.ID)
		open := false
		for _, w := range snap.Workspaces {
			open = open || taskWS(w, label, wsl)
		}
		for _, tb := range snap.Tabs {
			open = open || tb.Label == label
		}
		title := t.FM("upstream_title")
		if title == "" {
			title = t.FM("title")
		}
		source := "azure"
		if strings.Contains(t.FM("ticket"), "#") {
			source = "github"
		}
		r := StatusRow{
			ID: t.ID, Epic: t.FM("epic"), Space: t.Space, Title: title, State: t.FM("upstream_state"), Next: t.Next,
			Status: Active(t.FM("status")), Parked: t.FM("parked"), IdleS: t.IdleS, Open: open,
			Roles: roles(t, snap, false), Source: source, Labels: t.FM("upstream_labels"),
			Assignees: t.FM("upstream_assignees"), Stage: ptr(string(t.State.Stage)), Rounds: t.State.Rounds,
			Accept: ptr(t.Accept), Needs: needs(t), PRs: []string{}, Wts: t.Worktrees,
		}
		r.Flags()
		rows = append(rows, r)
	}
	sortRows(rows, func(r StatusRow) [3]string { return [3]string{r.Space, r.Epic, r.ID} })
	return rows
}

// needs is what the task waits on from the user ("approve plan", "ship? (acceptance 2/3)", "blocked env"…).
func needs(t Task) string {
	var out []string
	st := t.State
	if rd := st.Ready; rd != nil {
		next := string(rd.Next)
		if next == "" {
			next = "null"
		}
		switch {
		case rd.Kind == "plan":
			s := "approve plan"
			if rd.Check == "no" {
				s += " (check no)"
			}
			out = append(out, s)
		case next == "ship":
			s := "ship?"
			if p, tot, ok := strings.Cut(t.Accept, "/"); ok && p != tot {
				s += " (acceptance " + t.Accept + ")"
			}
			out = append(out, s)
		default:
			out = append(out, "confirm "+next)
		}
	}
	if len(st.EnvBlocked) > 0 {
		out = append(out, "blocked env")
	}
	if st.Stage == model.StageShip && t.Merged && st.Ready == nil {
		out = append(out, "PR merged → done")
	}
	if t.NotClosed {
		out = append(out, "done but not closed")
	}
	return strings.Join(out, ", ")
}

var (
	ghClosed = regexp.MustCompile(`(?i)^closed$`)
	ghQA     = regexp.MustCompile(`(?i)(^|,)(qa|test)(,|$)`)
	azDone   = regexp.MustCompile(`(?i)^(closed|done|removed)$`)
	azTest   = regexp.MustCompile(`(?i)test|qa|validat`)
	azReview = regexp.MustCompile(`(?i)review`)
	azActive = regexp.MustCompile(`(?i)^active$`)
	awaitRx  = regexp.MustCompile(`awaiting review`)
	draftRx  = regexp.MustCompile(` open draft`)
	mergedRx = regexp.MustCompile(` merged`)
)

func anyMatch(rx *regexp.Regexp, ss []string) bool {
	for _, s := range ss {
		if rx.MatchString(s) {
			return true
		}
	}
	return false
}

// Flags sets the PR flags from the PR lines and the board column from them and the tracker state.
// Ported from STATUS_COLUMN_JQ (dotfiles task/epic.sh): Azure Closed/Done/Removed → done, Test/QA/validat* →
// test, Review or a PR awaiting review → review, Active → in progress, else planned; GitHub closed or merged →
// done, label qa/test → test, awaiting review → review, a draft PR or an assignee → in progress, else planned.
func (r *StatusRow) Flags() {
	r.PRReview, r.PRDraft, r.PRMerged = anyMatch(awaitRx, r.PRs), anyMatch(draftRx, r.PRs), anyMatch(mergedRx, r.PRs)
	r.Column = r.column()
}

func (r *StatusRow) column() string {
	if r.Status == "done" {
		return "done"
	}
	if r.Source == "github" {
		switch {
		case ghClosed.MatchString(r.State) || r.PRMerged:
			return "done"
		case ghQA.MatchString(r.Labels):
			return "test"
		case r.PRReview:
			return "review"
		case r.PRDraft || r.Assignees != "":
			return "in progress"
		}
		return "planned"
	}
	switch {
	case azDone.MatchString(r.State):
		return "done"
	case azTest.MatchString(r.State):
		return "test"
	case azReview.MatchString(r.State) || r.PRReview:
		return "review"
	case azActive.MatchString(r.State):
		return "in progress"
	}
	return "planned"
}

// Colors of the status text (as on the board).
const (
	cC  = "\033[38;2;41;184;219m"
	cD  = "\033[38;2;107;107;107m"
	cY  = "\033[38;2;255;192;102m"
	cR  = "\033[0m"
	cRW = "\033[1;38;2;152;195;121m" // working
	cRB = "\033[1;38;2;244;71;71m"   // blocked
	cRD = "\033[38;2;86;182;194m"    // done
)

// Group is one epic's rows in the order status prints them (jq's group_by(.epic): by epic, stable).
func Group(rows []StatusRow) [][]StatusRow {
	s := append([]StatusRow(nil), rows...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].Epic < s[j].Epic })
	var out [][]StatusRow
	for i, r := range s {
		if i == 0 || r.Epic != s[i-1].Epic {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], r)
	}
	return out
}

// Header is the line that opens an epic's group (after a blank line).
func Header(g []StatusRow) string {
	n := 0
	for _, r := range g {
		if r.Open {
			n++
		}
	}
	return "\n" + cC + "▸ " + g[0].Epic + cR + cD + "  (" + strconv.Itoa(n) + " open)" + cR
}

// Lines is one task's lines in the status text, before the PR lines looked up live (r.PRs are printed here).
// Ported from cmd_status (dotfiles task/epic.sh).
func (r StatusRow) Lines() []string {
	var b strings.Builder
	b.WriteString("  ")
	if r.Open {
		b.WriteString(cC + "●")
	} else {
		b.WriteString(cD + "○")
	}
	b.WriteString(cR + " " + r.ID + "  " + cD + "cycle ")
	if r.Stage != nil {
		b.WriteString(*r.Stage)
	} else {
		b.WriteString("not set")
	}
	if r.Rounds > 0 {
		b.WriteString(" r" + strconv.Itoa(r.Rounds))
	}
	if r.Accept != nil {
		b.WriteString(" · acceptance " + *r.Accept + " passing")
	}
	if r.State != "" {
		b.WriteString(" · " + r.State)
	}
	switch {
	case r.Parked != "":
		b.WriteString(" parked " + r.Parked)
	case r.Status == "done":
		b.WriteString(" done")
	}
	b.WriteString(cR)
	for _, kv := range r.Roles.entries(false) {
		c := cD
		switch kv[1] {
		case "working":
			c = cRW
		case "blocked":
			c = cRB
		case "done":
			c = cRD
		}
		b.WriteString(" " + c + cut(kv[0], 4) + ":" + kv[1] + cR)
	}
	out := []string{b.String(), "     " + cD + cut(r.Title, 100) + cR}
	if r.Next != "" {
		out = append(out, "     next: "+cut(r.Next, 140))
	} else {
		out = append(out, "     "+cY+"next: (empty — the note has no Next step)"+cR)
	}
	if r.Needs != "" {
		out = append(out, "     "+cY+"needs: "+r.Needs+cR)
	}
	for _, p := range r.PRs {
		out = append(out, "     pr: "+p)
	}
	return out
}
