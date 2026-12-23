package cli

import (
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

func init() {
	register(Command{Name: "step", Usage: "step <from> <to> [--no-check]",
		Summary: "say whether a stage change is a usual step of the cycle",
		Run: func(args []string, out, errw io.Writer) error {
			e, err := newEnv(out, errw)
			if err != nil {
				return err
			}
			const usage = "step <from> <to> [--no-check]"
			noCheck := false
			st, err := e.parse(usage, args, 2, opts{"--no-check": &noCheck})
			if err != nil {
				return err
			}
			if len(st) != 2 {
				return e.usage(usage)
			}
			from, to := cycle.Normalize(st[0]), cycle.Normalize(st[1])
			if !cycle.Valid(to) {
				return fmt.Errorf("stage %q: one of %v or an exit: %v", to, cycle.Stages, cycle.Exits)
			}
			verdict := "usual"
			if !cycle.StepOK(from, to, !noCheck) {
				verdict = "unusual (allowed, with a warning)"
			}
			_, err = fmt.Fprintf(out, "%s → %s: %s\n", from, to, verdict)
			return err
		}})
}
