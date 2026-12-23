package cli

import (
	"fmt"
	"io"
)

func init() {
	register(Command{Name: "path", Usage: "path <id>", Summary: "the task's code folder", Run: runPath})
}

// runPath: ported from cmd_path (dotfiles bin/task).
func runPath(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if args, err = e.parse("path <id>", args, 1, nil); err != nil {
		return err
	}
	if len(args) != 1 {
		return e.usage("path <id>")
	}
	r, err := e.task(args[0])
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(e.out, r.Dir)
	return err
}
