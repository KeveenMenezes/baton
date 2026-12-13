package cli

import (
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

func init() {
	register(Command{Name: "step", Usage: "step <from> <to> [--no-check]",
		Summary: "say whether a stage change is a usual step of the cycle",
		Run: func(args []string, out, _ io.Writer) error {
			check := true
			var st []string
			for _, a := range args {
				if a == "--no-check" {
					check = false
				} else {
					st = append(st, a)
				}
			}
			if len(st) != 2 {
				return fmt.Errorf("usage: baton step <from> <to> [--no-check]")
			}
			from, to := cycle.Normalize(st[0]), cycle.Normalize(st[1])
			if !cycle.Valid(to) {
				return fmt.Errorf("stage %q: one of %v or an exit: %v", to, cycle.Stages, cycle.Exits)
			}
			verdict := "usual"
			if !cycle.StepOK(from, to, check) {
				verdict = "unusual (asks before moving)"
			}
			_, err := fmt.Fprintf(out, "%s → %s: %s\n", from, to, verdict)
			return err
		}})
}
