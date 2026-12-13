package cycle

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
)

// FactsOf counts the criteria and lists the open blocking findings, for the transitions.
func FactsOf(acc []model.Criterion, rev []model.Finding) Facts {
	f := Facts{Total: len(acc), Blocking: BlockingText(rev)}
	for _, c := range acc {
		if c.Passes {
			f.Passing++
		}
	}
	return f
}

// AddCriterion appends a criterion with the next free id (a1, a2, …; never reused while the highest stays).
// Ported from cmd_accept add (dotfiles task/cycle.sh).
func AddCriterion(acc []model.Criterion, desc string, steps []string) ([]model.Criterion, string) {
	top := 0
	for _, c := range acc {
		if n, err := strconv.Atoi(strings.TrimPrefix(c.ID, "a")); err == nil && n > top {
			top = n
		}
	}
	id := "a" + strconv.Itoa(top+1)
	if steps == nil {
		steps = []string{}
	}
	return append(append([]model.Criterion{}, acc...), model.Criterion{ID: id, Description: desc, Steps: steps}), id
}

// FindCriterion returns the index of criterion id, or -1.
func FindCriterion(acc []model.Criterion, id string) int {
	for i, c := range acc {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// ErrNoCriterion is the error for an unknown criterion id.
func ErrNoCriterion(aid, id string) error {
	return fmt.Errorf("no criterion %s (task accept %s list)", aid, id)
}

// Verdict records a run of criterion aid: passes or not, when, and the evidence (an empty note removes the old one).
// It returns the Log entry and the message.
// Ported from cmd_accept pass|fail (dotfiles task/cycle.sh).
func Verdict(acc []model.Criterion, id, aid string, pass bool, note string, at string) ([]model.Criterion, string, string, error) {
	i := FindCriterion(acc, aid)
	if i < 0 {
		return acc, "", "", ErrNoCriterion(aid, id)
	}
	out := append([]model.Criterion{}, acc...)
	out[i].Passes, out[i].At, out[i].Note = pass, at, note
	word := "fails"
	if pass {
		word = "passes"
	}
	count := FactsOf(out, nil).Count()
	line := fmt.Sprintf("acceptance: %s %s (%s)", aid, word, count)
	if note != "" {
		line += " — " + note
	}
	return out, line, fmt.Sprintf("%s %s · %s passing", aid, word, count), nil
}

// RemoveCriterion drops criterion aid.
func RemoveCriterion(acc []model.Criterion, id, aid string) ([]model.Criterion, error) {
	i := FindCriterion(acc, aid)
	if i < 0 {
		return acc, ErrNoCriterion(aid, id)
	}
	return append(append([]model.Criterion{}, acc[:i]...), acc[i+1:]...), nil
}

// CriteriaText is `task accept list`: each criterion with its state, steps and note, then the count.
func CriteriaText(acc []model.Criterion) string {
	var b strings.Builder
	for _, c := range acc {
		st := "· todo"
		switch {
		case c.Passes:
			st = "✓ pass"
		case c.At != "":
			st = "✗ fail"
		}
		fmt.Fprintf(&b, "%s  %s  %s\n", c.ID, st, c.Description)
		for _, s := range c.Steps {
			fmt.Fprintf(&b, "      - %s\n", s)
		}
		if c.Note != "" {
			fmt.Fprintf(&b, "      note: %s\n", c.Note)
		}
	}
	fmt.Fprintf(&b, "%s passing\n", FactsOf(acc, nil).Count())
	return b.String()
}

// BlockingText is the open blocking findings in one line ("" when none).
// Ported from cycle_findings_text (dotfiles task/cycle.sh).
func BlockingText(rev []model.Finding) string {
	var out []string
	for _, f := range rev {
		if f.Status == "open" && f.Severity == "blocking" {
			out = append(out, fmt.Sprintf("[%s] %s %s", f.ID, f.Loc(), f.Summary))
		}
	}
	return strings.Join(out, "; ")
}

// AddFinding appends a finding (f1, f2, … by position) on loc "file[:line]" at commit sha.
// Ported from cmd_review_finding add (dotfiles task/cycle.sh).
func AddFinding(rev []model.Finding, sev, loc, summary, sha string) ([]model.Finding, string, error) {
	if sev != "blocking" && sev != "minor" {
		return rev, "", fmt.Errorf("severity: blocking or minor")
	}
	file, line := loc, 0
	if i := strings.Index(loc, ":"); i >= 0 {
		file = loc[:i]
		if n, err := strconv.Atoi(loc[strings.LastIndex(loc, ":")+1:]); err == nil {
			line = n
		}
	}
	id := "f" + strconv.Itoa(len(rev)+1)
	return append(append([]model.Finding{}, rev...), model.Finding{ID: id, Severity: sev, File: file, Line: line,
		Summary: summary, Status: "open", SHA: sha}), id, nil
}

// SetFinding changes a finding's status (open, fixed or accepted).
func SetFinding(rev []model.Finding, fid, status string) ([]model.Finding, error) {
	if status != "open" && status != "fixed" && status != "accepted" {
		return rev, fmt.Errorf("status: open, fixed or accepted")
	}
	out := append([]model.Finding{}, rev...)
	for i := range out {
		if out[i].ID == fid {
			out[i].Status = status
			return out, nil
		}
	}
	return rev, fmt.Errorf("no finding %s", fid)
}

// FindingsText is `task review-finding list`.
func FindingsText(rev []model.Finding) string {
	var b strings.Builder
	for _, f := range rev {
		fmt.Fprintf(&b, "%s  %s  %s  %s  %s\n", f.ID, f.Severity, f.Status, f.Loc(), f.Summary)
	}
	return b.String()
}
