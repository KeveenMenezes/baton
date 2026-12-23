package cyclepanel

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
)

// Help is the ? line.
const Help = tui.ActionHelp + " · k check yes/no · c PR comments · d post the drafts · r redraw · ctrl-c close"

// Keys are the panel's keys: the action keys every screen has (tui.Act), and k, c and d, which are only here. The
// commands run through Act (baton), as the user (TASK_STAGE_BY=user is in its environment).
// Ported from cycle_key (dotfiles task/cycle.sh).
type Keys struct {
	ID   string
	Load func() Data // read again at every key, as the bash state_read
	Act  tui.Actions
	Now  func() time.Time

	pending   string // PANEL_PENDING: "s" (the stage picker) or "d:<drafts>"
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

// Key handles one key; the command it returns sets the message line.
func (k *Keys) Key(key string) tea.Cmd {
	now, pending := k.Now(), k.pending
	if now.Sub(k.pendingAt) > time.Minute {
		pending = ""
	}
	k.pending = "" // a pending key is only for the next one
	if pending == tui.KeyStage {
		if args := tui.ActStage(k.ID, key); args != nil {
			return k.run(args...)
		}
		return panel.Say("no stage picked")
	}
	if args := tui.Act(k.ID, key); args != nil {
		return k.run(args...)
	}
	switch key {
	case tui.KeyStage:
		k.pending, k.pendingAt = key, now
		return panel.Say(tui.StageMenu())
	case "k": // the check decision: at the plan gate it changes the proposal; later it overrides the approved one
		st := k.Load().State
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
				return panel.Msg("could not set the check (stage " + k.ID + " --check " + cur + ")")
			}
			return panel.Msg("check: " + cur)
		}
	case "c":
		return k.run("pr", k.ID, "comments", "--send")
	case "d":
		return k.drafts(k.Load(), pending, now)
	case "?":
		return panel.Say(Help)
	}
	return nil
}

// drafts is d: the first press shows the drafts, the second posts only those. Ported from cycle_drafts_key_run.
func (k *Keys) drafts(d Data, pending string, now time.Time) tea.Cmd {
	if len(d.Drafts) == 0 {
		return panel.Say("no drafts")
	}
	summary := strings.Join(d.Drafts, ";")
	if r := []rune(summary); len(r) > 200 {
		summary = string(r[:200])
	}
	if pending != "d:"+summary {
		k.pending, k.pendingAt = "d:"+summary, now
		return panel.Say("press d again to post: " + summary)
	}
	return k.run("pr", k.ID, "drafts", "--post", "--yes")
}
