package cycle

import (
	"fmt"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
)

// BlockStart opens the generated block under a note's "## Next step".
const BlockStart = "<!-- auto:start: written by task from .task/ (stage, criteria, findings, PR); write your own line above it -->"

// BlockEnd closes it.
const BlockEnd = "<!-- auto:end -->"

// Snapshot is everything the summary reads: the task's .task files.
type Snapshot struct {
	State model.State
	Acc   []model.Criterion
	Rev   []model.Finding
	PR    model.PRs
	Prog  string // the command's name in the texts ("": baton)
}

func plural(n int, w string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, w)
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func (s Snapshot) open() (open []model.Finding, blocking int) {
	for _, f := range s.Rev {
		if f.Status == "open" {
			open = append(open, f)
			if f.Severity == "blocking" {
				blocking++
			}
		}
	}
	return open, blocking
}

func crit(c model.Criterion) string {
	st := "todo"
	switch {
	case c.Passes:
		st = "pass"
	case c.At != "":
		st = "FAIL"
	}
	return fmt.Sprintf("%s %s: %s", c.ID, st, c.Description)
}

func find1(f model.Finding) string {
	return fmt.Sprintf("%s %s %s: %s", f.ID, f.Severity, f.Loc(), f.Summary)
}

// Line is the cycle in one line: stage, round, plan / check, what waits, acceptance, findings, PR.
// Ported from cycle-summary.sh --line (dotfiles task).
func (s Snapshot) Line() string {
	st := s.State
	stage := string(st.Stage)
	if stage == "" {
		stage = "none"
	}
	head := "stage " + stage
	if st.Rounds > 0 {
		head += fmt.Sprintf(" (round %d)", st.Rounds)
	}
	parts := []string{head}
	switch st.Stage {
	case model.StageBuild:
		if st.PlanApproved {
			c := st.Check
			if c == "" {
				c = "yes"
			}
			parts = append(parts, "plan approved (check "+c+")")
		} else {
			parts = append(parts, "plan not approved yet")
		}
	case model.StageCheck:
		p := st.CheckPhase
		if p == "" {
			p = model.PhaseReview
		}
		parts = append(parts, "check: "+p)
	}
	switch {
	case st.Ready != nil && st.Ready.Kind == "plan":
		parts = append(parts, "waiting for the plan approval")
	case st.Ready != nil:
		parts = append(parts, fmt.Sprintf("ready for %s, waiting for the user", st.Ready.Next))
	case len(st.EnvBlocked) > 0:
		parts = append(parts, "blocked: env ("+strings.Join(st.EnvBlocked, ", ")+")")
	}
	if len(s.Acc) > 0 {
		parts = append(parts, "acceptance "+FactsOf(s.Acc, nil).Count())
	}
	if open, blk := s.open(); len(open) > 0 {
		f := plural(len(open), "open finding")
		if blk > 0 {
			f += fmt.Sprintf(" (%d blocking)", blk)
		}
		parts = append(parts, f)
	}
	if len(s.PR.PRs) > 0 {
		prs := make([]string, len(s.PR.PRs))
		for i, p := range s.PR.PRs {
			st := strings.ToLower(p.State)
			switch {
			case p.Merged:
				st = "merged"
			case p.Draft:
				st = "draft"
			}
			prs[i] = fmt.Sprintf("%s#%d %s", p.Repo, p.Number, st)
		}
		pr := "PR " + strings.Join(prs, ", ")
		if s.PR.Stale {
			pr += " (stale)"
		}
		parts = append(parts, pr)
	}
	return strings.Join(parts, " · ")
}

// Brief is the line for a briefing, then every criterion and every open finding.
// Ported from cycle-summary.sh --brief (dotfiles task).
func (s Snapshot) Brief() string {
	out := "Cycle now: " + s.Line() + "."
	if len(s.Acc) > 0 {
		c := make([]string, len(s.Acc))
		for i, a := range s.Acc {
			c[i] = crit(a)
		}
		out += " Acceptance criteria: " + strings.Join(c, "; ") + "."
	}
	if open, _ := s.open(); len(open) > 0 {
		f := make([]string, len(open))
		for i, x := range open {
			f[i] = find1(x)
		}
		out += " Open findings: " + strings.Join(f, "; ") + "."
	}
	return out
}

// Block is the generated block under "## Next step" (markers included, one line each, ending in "\n").
// Ported from cycle-summary.sh --block (dotfiles task).
func (s Snapshot) Block() string {
	lines := []string{BlockStart, "- " + s.Line()}
	var todo []model.Criterion
	for _, c := range s.Acc {
		if !c.Passes {
			todo = append(todo, c)
		}
	}
	for i, c := range todo {
		if i == 6 {
			break
		}
		st := "todo"
		if c.At != "" {
			st = "FAIL"
		}
		d := []rune(c.Description)
		desc := c.Description
		if len(d) > 100 {
			desc = string(d[:99]) + "…"
		}
		lines = append(lines, fmt.Sprintf("- %s %s: %s", st, c.ID, desc))
	}
	if len(todo) > 6 {
		lines = append(lines, fmt.Sprintf("- … %d more pending (%s accept . list)", len(todo)-6, progOr(s.Prog)))
	}
	open, _ := s.open()
	for i, f := range open {
		if i == 5 {
			break
		}
		lines = append(lines, "- finding "+find1(f))
	}
	lines = append(lines, BlockEnd)
	return strings.Join(lines, "\n") + "\n"
}
