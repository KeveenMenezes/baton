package cli

import (
	"fmt"
	"io"
	"slices"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
)

// Acceptance criteria (.task/acceptance.json) and review findings (.task/review.json).
// Ported from cmd_accept, cmd_review_finding (dotfiles task/cycle.sh).

func init() {
	register(Command{Name: "accept", Usage: `accept <id|.> add|pass|fail|rm|list …`,
		Summary: "acceptance criteria: the implementer adds them, only the tester flips them", Run: runAccept})
	finding := Command{Usage: `finding <id|.> add|set|list …`,
		Summary: "review findings: the reviewer records them, the implementer fixes them", Run: runFinding}
	finding.Name = "finding"
	register(finding)
	finding.Name, finding.Hidden = "review-finding", true // the name in the bash task
	register(finding)
}

func runAccept(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) < 2 {
		return e.usage(`accept <id|.> add "<description>" [--step "…"]… | pass|fail <aid> [--note "…"] | rm <aid> | list [--json]`)
	}
	id, sub, args := args[0], args[1], args[2:]
	r, err := e.task(id)
	if err != nil {
		return err
	}
	switch sub {
	case "add":
		const usage = `accept <id|.> add "<description>" [--step "…"]…`
		var steps []string
		rest, err := e.parse(usage, args, -1, opts{"--step": &steps})
		if err != nil {
			return err
		}
		if slices.Contains(steps, "") {
			return fmt.Errorf("--step needs a text")
		}
		if len(rest) > 1 {
			return fmt.Errorf("one description per criterion (quote it); steps go in --step")
		}
		desc := value(rest, 0)
		if desc == "" {
			return e.usage(usage)
		}
		var aid string
		if _, err := e.st.UpdateAcceptance(r.NoteDir, func(acc []model.Criterion) ([]model.Criterion, error) {
			acc, aid = cycle.AddCriterion(acc, desc, steps)
			return acc, nil
		}); err != nil {
			return err
		}
		e.refresh(r)
		_, err = fmt.Fprintln(out, aid)
		return err
	case "pass", "fail":
		var note string
		usage := `accept <id|.> ` + sub + ` <aid> [--note "…"]`
		rest, err := e.parse(usage, args, 1, opts{"--note": &note})
		if err != nil {
			return err
		}
		aid := value(rest, 0)
		if aid == "" {
			return e.usage(usage)
		}
		var line, msg string
		if _, err := e.st.UpdateAcceptance(r.NoteDir, func(acc []model.Criterion) ([]model.Criterion, error) {
			var err error
			acc, line, msg, err = cycle.Verdict(acc, r.ID, aid, sub == "pass", note, cycle.StampOf(host.Now()).At)
			return acc, err
		}); err != nil {
			return err
		}
		e.logTask(r, line)
		e.info(cycle.Label(r.ID) + ": " + msg)
		return nil
	case "rm":
		rest, err := e.parse("accept <id|.> rm <aid>", args, 1, nil)
		if err != nil {
			return err
		}
		aid := value(rest, 0)
		if _, err := e.st.UpdateAcceptance(r.NoteDir, func(acc []model.Criterion) ([]model.Criterion, error) {
			return cycle.RemoveCriterion(acc, r.ID, aid)
		}); err != nil {
			return err
		}
		e.refresh(r)
		return nil
	case "list":
		var asJSON bool
		if _, err := e.parse("accept <id|.> list [--json]", args, 0, opts{"--json": &asJSON}); err != nil {
			return err
		}
		if asJSON {
			b, err := store.Raw(r.NoteDir, store.AcceptanceFile, "[]")
			if err == nil {
				_, err = out.Write(b)
			}
			return err
		}
		acc, err := e.st.Acceptance(r.NoteDir)
		if err != nil {
			return err
		}
		if len(acc) == 0 {
			e.info(fmt.Sprintf(`%s: no acceptance criteria yet (%s accept %s add "…")`, cycle.Label(r.ID), e.Prog, r.ID))
			return nil
		}
		_, err = io.WriteString(out, cycle.CriteriaText(acc))
		return err
	}
	return fmt.Errorf("%s accept: unknown command '%s'", e.Prog, sub)
}

const findingAdd = `finding <id> add <blocking|minor> <file[:line]> "summary"`

func runFinding(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) < 2 {
		return e.usage(`finding <id> add <blocking|minor> <file[:line]> "summary" | set <fid> open|fixed|accepted | list [--json]`)
	}
	id, sub, args := args[0], args[1], args[2:]
	r, err := e.task(id)
	if err != nil {
		return err
	}
	if err := store.EnsureList(r.NoteDir, store.ReviewFile); err != nil {
		return err
	}
	switch sub {
	case "add":
		args, err := e.parse(findingAdd, args, 3, nil)
		if err != nil {
			return err
		}
		sev, loc, sum := value(args, 0), value(args, 1), value(args, 2)
		if sev != "blocking" && sev != "minor" {
			return fmt.Errorf("severity: blocking or minor")
		}
		if loc == "" || sum == "" {
			return e.usage(findingAdd)
		}
		sha := store.FindingSHA(r.Dir, loc)
		var fid string
		if _, err := e.st.UpdateReview(r.NoteDir, func(rev []model.Finding) ([]model.Finding, error) {
			var err error
			rev, fid, err = cycle.AddFinding(rev, sev, loc, sum, sha)
			return rev, err
		}); err != nil {
			return err
		}
		e.logTask(r, fmt.Sprintf("review: %s finding on %s — %s", sev, loc, sum))
		_, err = fmt.Fprintln(out, fid)
		return err
	case "set":
		args, err := e.parse("finding <id> set <fid> open|fixed|accepted", args, 2, nil)
		if err != nil {
			return err
		}
		fid, status := value(args, 0), value(args, 1)
		if _, err := e.st.UpdateReview(r.NoteDir, func(rev []model.Finding) ([]model.Finding, error) {
			return cycle.SetFinding(rev, fid, status)
		}); err != nil {
			return err
		}
		e.logTask(r, fmt.Sprintf("review: finding %s %s", fid, status))
		return nil
	case "list":
		var asJSON bool
		if _, err := e.parse("finding <id> list [--json]", args, 0, opts{"--json": &asJSON}); err != nil {
			return err
		}
		if asJSON {
			b, err := store.Raw(r.NoteDir, store.ReviewFile, "[]")
			if err == nil {
				_, err = out.Write(b)
			}
			return err
		}
		rev, err := e.st.Review(r.NoteDir)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, cycle.FindingsText(rev))
		return err
	}
	return fmt.Errorf("%s finding: unknown command '%s'", e.Prog, sub)
}
