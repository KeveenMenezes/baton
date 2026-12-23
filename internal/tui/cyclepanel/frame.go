// Package cyclepanel is the cycle panel of a task (`cycle <id> --watch`): the stage strip, the time in the stage,
// what waits on the user, acceptance, findings, map, Next step and the last changes; its keys approve, confirm,
// flip the check, jump to a stage, pause, ask for a stage, send PR comments and post drafts.
// Ported from cycle_frame and cycle_key (dotfiles task/cycle.sh).
package cyclepanel

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// PR is what the panel shows of .task/pr.json (Present: the file is there and not empty).
type PR struct {
	Present     bool
	NewComments int  // comments by others not sent to the implementer yet (pr_new_comments)
	Merged      bool // any PR merged
	Stale       bool
	StaleSince  time.Time // pr.json's mtime
}

// Data is everything the panel reads of a task.
type Data struct {
	ID      string
	Account string // personal, or the work account's name
	State   model.State
	Acc     []model.Criterion
	Rev     []model.Finding
	HasRev  bool // review.json is not empty
	Map     cycle.Map
	HasMap  bool // map.json is not empty
	PR      PR
	Drafts  []string // pr_drafts' listing: "reply <cid>: …", "nudge (copied, not posted): …"; empty: none
	Replies int      // the reply drafts
	Nudge   bool     // drafts/nudge.md
	Next    string   // the note's "## Next step" lines (the auto markers left out)
}

var labelRe = regexp.MustCompile(`^([0-9]+)-(.+)$`)

// Label is the task's label: "8880 · migracao" for an id with a number first. Ported from task_label (bin/task).
func Label(id string) string {
	if m := labelRe.FindStringSubmatch(id); m != nil {
		return m[1] + " · " + m[2]
	}
	return id
}

// AccountTag is the account cue: personal in teal, the work account in amber. Ported from space_tag.
func AccountTag(account string) string {
	if account == "personal" {
		return tui.Teal + "personal" + tui.Reset
	}
	return tui.Amber + account + tui.Reset
}

// Title is the header line of a task panel. Ported from cycle_title.
func Title(id, panel, account string) string {
	return tui.Bold + Label(id) + tui.Reset + tui.Dim + "  " + panel + tui.Reset + "  " + AccountTag(account)
}

// AcceptCount is "N/M" passing ("" without criteria). Ported from accept_count.
func AcceptCount(acc []model.Criterion) string {
	if len(acc) == 0 {
		return ""
	}
	n := 0
	for _, c := range acc {
		if c.Passes {
			n++
		}
	}
	return fmt.Sprintf("%d/%d", n, len(acc))
}

func allPass(acc []model.Criterion) bool {
	for _, c := range acc {
		if !c.Passes {
			return false
		}
	}
	return true
}

// Opts are the frame's surroundings: the clock's zone (the "since" line is local time) and now (for a change
// without a time).
type Opts struct {
	Loc *time.Location
	Now time.Time
	// Prog is the command's name in the hints ("": baton).
	Prog string
}

// Frame draws the panel for a size (cols wide; lines is the pane's height, the panel loop cuts the frame).
func Frame(d Data, cols int, o Opts) string {
	loc, prog := o.Loc, o.Prog
	if prog == "" {
		prog = "baton"
	}
	if loc == nil {
		loc = time.Local
	}
	D, R, B, Y := tui.Dim, tui.Reset, tui.Bold, tui.Amber
	st := d.State
	var out []string
	out = append(out, Title(d.ID, "cycle", d.Account), "")
	// strip: done stages ✓ in their color, the current one bold and marked, the rest grey
	i := -1
	for k, s := range cycle.Stages {
		if s == st.Stage {
			i = k
		}
	}
	line := ""
	for k, s := range cycle.Stages {
		c := tui.StageColor(string(s))
		switch {
		case i >= 0 && k < i:
			line += c + "✓ " + string(s) + R
		case k == i:
			line += B + c + "▶ " + string(s) + R
		default:
			line += D + "· " + string(s) + R
		}
		if k < len(cycle.Stages)-1 {
			line += D + " ─ " + R
		}
	}
	out = append(out, line, status(d, loc, o.Now, prog), "")
	var waits []string
	if r := st.Ready; r != nil {
		switch {
		case r.Kind == "plan":
			check := r.Check
			if check == "" {
				check = "yes (not stated)"
			}
			if r.CheckWhy != "" {
				check += " — " + r.CheckWhy
			}
			waits = append(waits, Y+"approve plan:"+R+" "+r.Note+"  "+D+"(y)"+R,
				Y+"check:"+R+" "+check+"  "+D+"(k flips it)"+R)
		case r.Next == model.StageShip:
			note := ""
			if r.Note != "" {
				note = ": " + r.Note
			}
			waits = append(waits, Y+"ship?"+R+" check all clear"+note+"  "+D+"(y)"+R)
			if !allPass(d.Acc) {
				waits = append(waits, Y+"acceptance only "+AcceptCount(d.Acc)+" passing"+R+" "+D+"("+prog+" accept "+d.ID+" list)"+R)
			}
		default:
			from := string(r.From)
			if from == "" {
				from = "?"
			}
			note := ""
			if r.Note != "" {
				note = ": " + r.Note
			}
			waits = append(waits, Y+"confirm:"+R+" "+from+" → "+string(r.Next)+note+"  "+D+"(y)"+R)
		}
	}
	if len(st.EnvBlocked) > 0 {
		waits = append(waits, Y+"blocked: env"+R+" "+strings.Join(st.EnvBlocked, "; ")+"  "+D+"("+prog+" preflight "+d.ID+" when fixed)"+R)
	}
	if acc := AcceptCount(d.Acc); acc != "" {
		if allPass(d.Acc) {
			out = append(out, D+"acceptance: "+acc+" passing"+R)
		} else {
			y := ""
			if st.Stage == model.StageShip {
				y = Y
			}
			out = append(out, D+"acceptance: "+y+acc+" passing"+R)
		}
	}
	if d.HasRev {
		fb, fm := 0, 0
		for _, f := range d.Rev {
			if f.Status == "open" && f.Severity == "blocking" {
				fb++
			}
			if f.Status == "open" && f.Severity == "minor" {
				fm++
			}
		}
		if fb+fm > 0 {
			out = append(out, fmt.Sprintf("%sfindings: %d blocking, %d minor open%s", D, fb, fm, R))
		}
	}
	if d.HasMap {
		done, doing, failed := 0, 0, 0
		for _, n := range d.Map.Nodes {
			switch cycle.NormStatus(n.Status) {
			case "done":
				done++
			case "doing":
				doing++
			case "failed":
				failed++
				waits = append(waits, Y+"failed:"+R+" "+n.Label+" ("+n.ID+")")
			}
		}
		m := fmt.Sprintf("%d/%d done", done, len(d.Map.Nodes))
		if doing > 0 {
			m += fmt.Sprintf(" · %d doing", doing)
		}
		if failed > 0 {
			m += fmt.Sprintf(" · %d failed", failed)
		}
		out = append(out, D+"map: "+m+R)
	}
	if p := d.PR; p.Present {
		if p.NewComments > 0 {
			s := ""
			if p.NewComments > 1 {
				s = "s"
			}
			waits = append(waits, fmt.Sprintf("%sPR:%s %d new comment%s (c sends them to the implementer)", Y, R, p.NewComments, s))
		}
		if p.Merged {
			waits = append(waits, Y+"PR merged:"+R+" y exits to done")
		}
		if p.Stale {
			waits = append(waits, D+"PR data stale since "+p.StaleSince.In(loc).Format("15:04")+" (gh failed: VPN?)"+R)
		}
	}
	if d.Replies > 0 {
		w := "y"
		if d.Replies > 1 {
			w = "ies"
		}
		waits = append(waits, fmt.Sprintf("%sdrafts:%s %d repl%s (d posts them)", Y, R, d.Replies, w))
	}
	if d.Nudge {
		waits = append(waits, Y+"nudge:"+R+" no answer for 24 working hours (d copies it)")
	}
	if len(waits) > 0 {
		out = append(out, "", B+"waiting on you"+R)
		for _, w := range waits {
			out = append(out, "  "+w)
		}
	}
	if next := headBytes(d.Next, 1200); next != "" {
		w := 40
		if cols > 10 {
			w = cols - 2
		}
		out = append(out, "", B+"next step"+R)
		folded := Fold(next, w)
		if len(folded) > 8 {
			folded = folded[:8]
		}
		for _, l := range folded {
			out = append(out, "  "+l)
		}
	}
	out = append(out, "", D+lastChanges(st.StageLog)+R)
	return strings.Join(out, "\n")
}

// status is the line under the strip: since when, the check's phase, the plan, the round.
func status(d Data, loc *time.Location, now time.Time, prog string) string {
	st := d.State
	D, R, Y := tui.Dim, tui.Reset, tui.Amber
	if st.Stage == model.StageNone {
		return Y + "stage not set" + R + D + ": " + prog + " open " + d.ID + " starts it in build" + R
	}
	s := string(st.Stage)
	if n := len(st.StageLog); n > 0 {
		ts := st.StageLog[n-1].TS
		at := now
		if ts != 0 {
			at = time.Unix(ts, 0)
		}
		s = "in " + s + " since " + at.In(loc).Format("Mon 02 Jan 15:04")
	}
	if st.Stage == model.StageCheck {
		if st.CheckPhase == model.PhaseTest {
			s += " · review ✓ → test"
		} else {
			s += " · review → test"
		}
	}
	if st.Stage == model.StageBuild {
		if st.PlanApproved {
			s += " · plan approved"
			if st.Check == "no" {
				s += " · check: no"
			}
		} else {
			s += " · plan to approve"
		}
	}
	if st.Rounds > 0 {
		s += fmt.Sprintf(" · round %d", st.Rounds)
	}
	return D + s + R
}

// lastChanges is the last three stage changes: "HH:MM from → stage".
func lastChanges(log []model.Transition) string {
	if len(log) > 3 {
		log = log[len(log)-3:]
	}
	var p []string
	for _, t := range log {
		at := ""
		if len(t.At) >= 16 {
			at = t.At[11:16]
		} else if len(t.At) > 11 {
			at = t.At[11:]
		}
		from := string(t.From)
		if from == "" {
			from = "·"
		}
		p = append(p, at+" "+from+" → "+string(t.Stage))
	}
	return strings.Join(p, "  ")
}

// NextStep is the note's "## Next step" section as the panel shows it: its non-blank lines, without the generated
// block's markers. Ported from the awk of cycle_frame.
func NextStep(note string) string {
	var out []string
	in := false
	for _, l := range strings.Split(note, "\n") {
		switch {
		case strings.HasPrefix(l, "## Next step"):
			in = true
			continue
		case strings.HasPrefix(l, "## "):
			in = false
		}
		if !in || strings.HasPrefix(l, "<!-- auto:") || strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// headBytes is head -c n, without cutting a character.
func headBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Fold wraps each line at w characters, breaking after the last blank when there is one. Ported from fold -s -w.
func Fold(text string, w int) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		r := []rune(l)
		for len(r) > w {
			cut := w
			for j := w - 1; j > 0; j-- {
				if r[j] == ' ' || r[j] == '\t' {
					cut = j + 1
					break
				}
			}
			out = append(out, string(r[:cut]))
			r = r[cut:]
		}
		out = append(out, string(r))
	}
	return out
}
