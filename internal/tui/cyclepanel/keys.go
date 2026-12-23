package cyclepanel

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
)

// Help is the ? line.
const Help = "y approve plan / confirm · k check yes/no · g go to a stage · p pause · s ask for a stage · c PR comments · a approve drafts · r redraw · q quit"

// Keys are the panel's keys. y approves the plan, confirms a proposal or exits a merged PR to done; g then a letter
// jumps to a stage (b build, c check, s ship, d done, x discarded, p paused); an unusual step needs the key twice
// within a minute. The actions run through Act (baton), as the user (TASK_STAGE_BY=user is in its environment).
// Ported from cycle_key (dotfiles task/cycle.sh).
type Keys struct {
	ID   string
	Load func() Data // read again at every key, as the bash state_read
	Act  tui.Actions
	Now  func() time.Time

	pending   string // PANEL_PENDING: "g", "<key><target>" or "a:<drafts>"
	pendingAt time.Time
}

// Pending is the confirmation waiting for its second key ("" when none).
func (k *Keys) Pending() string { return k.pending }

func (k *Keys) run(args ...string) tea.Cmd {
	return func() tea.Msg {
		out, _ := k.Act.Run(context.Background(), args...)
		return panel.Msg(tui.LastLine(out))
	}
}

var picks = map[string]model.Stage{"b": model.StageBuild, "c": model.StageCheck, "s": model.StageShip,
	"d": model.StageDone, "x": model.StageDiscarded, "p": model.StagePaused}

// NothingToConfirm is y's answer when no plan or stage is proposed.
const NothingToConfirm = "nothing to confirm (no plan or stage proposed)"

// proposed is what y confirms: the plan, or a stage — the proposed one, or done in ship once the PR merged (there it
// is information). Neither: nothing is proposed.
func proposed(d Data) (plan bool, next model.Stage) {
	st := d.State
	switch {
	case st.Ready != nil && st.Ready.Kind == "plan":
		return true, ""
	case st.Ready != nil && st.Ready.Next != "":
		return false, st.Ready.Next
	case st.Stage == model.StageShip && d.PR.Merged:
		return false, model.StageDone
	}
	return false, ""
}

// unusual says why a move needs a second yes ("" when it is a usual step).
func unusual(st model.State, target model.Stage) string {
	if cycle.StepOK(st.Stage, target, st.Check != "no") {
		return ""
	}
	from := string(st.Stage)
	if from == "" {
		from = "no stage"
	}
	return from + " → " + string(target) + " is not a usual step"
}

// Confirm is y outside the panel (the hub): the command that confirms what is proposed, nil when nothing is, and why
// it should be asked first ("" for a usual step).
func Confirm(id string, d Data) (args []string, why string) {
	plan, next := proposed(d)
	switch {
	case plan:
		return []string{"approve", id}, ""
	case next == "":
		return nil, ""
	}
	return []string{"stage", id, string(next), "--yes"}, unusual(d.State, next)
}

// Key handles one key; the command it returns sets the message line.
func (k *Keys) Key(key string) tea.Cmd {
	now := k.Now()
	// a pending confirmation is only for the same key, pressed again within a minute
	if k.pending != "" && k.pending != "g" && (k.pending[:1] != key || now.Sub(k.pendingAt) > time.Minute) {
		k.pending = ""
	}
	k.pendingAt = now
	d := k.Load()
	st := d.State
	var target model.Stage
	if k.pending == "g" { // the stage picker's second key
		k.pending = ""
		t, ok := picks[key]
		if !ok {
			return panel.Say("no stage picked")
		}
		target, key = t, "g"
	} else {
		switch key {
		case "y":
			plan, next := proposed(d)
			if plan {
				return k.run("approve", k.ID)
			}
			if next == "" {
				return panel.Say(NothingToConfirm)
			}
			target = next
		case "g":
			k.pending = "g"
			return panel.Say("go to: b build · c check · s ship · d done · x discarded · p paused")
		case "p":
			target = model.StagePaused
		case "k": // the check decision: at the plan gate it changes the proposal; later it overrides the approved one
			cur := st.Check
			if st.Ready != nil && st.Ready.Kind == "plan" {
				cur = st.Ready.Check
			}
			if cur == "" || cur == "yes" {
				cur = "no"
			} else {
				cur = "yes"
			}
			return func() tea.Msg {
				if _, err := k.Act.Run(context.Background(), "stage", k.ID, "--check", cur); err != nil {
					return panel.Msg("could not set the check (task stage " + k.ID + " --check " + cur + ")")
				}
				return panel.Msg("check: " + cur)
			}
		case "s": // the implementer proposes a stage from the development work
			return k.run("cycle", k.ID, "--ask-stage")
		case "c":
			return k.run("pr", k.ID, "comments", "--send")
		case "a":
			return k.drafts(d)
		case "?":
			return panel.Say(Help)
		default:
			return nil
		}
	}
	why := ""
	// (the picker is the user's explicit choice: no second press)
	if key != "g" {
		why = unusual(st, target)
	}
	if why != "" && k.pending != key+string(target) {
		k.pending = key + string(target)
		return panel.Say("press " + key + " again for " + string(target) + ": " + why) // the key first: narrow panes cut the line
	}
	k.pending = ""
	return k.run("stage", k.ID, string(target), "--yes")
}

// drafts is a: the first press shows the drafts, the second posts only those. Ported from cycle_drafts_key_run.
func (k *Keys) drafts(d Data) tea.Cmd {
	if len(d.Drafts) == 0 {
		return panel.Say("no drafts")
	}
	summary := strings.Join(d.Drafts, ";")
	if r := []rune(summary); len(r) > 200 {
		summary = string(r[:200])
	}
	if k.pending != "a:"+summary {
		k.pending = "a:" + summary
		return panel.Say("press a again to post: " + summary)
	}
	k.pending = ""
	return k.run("pr", k.ID, "drafts", "--post", "--yes")
}
