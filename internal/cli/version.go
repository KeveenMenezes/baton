package cli

import (
	"fmt"
	"io"
)

// Version is set at build time (-ldflags "-X github.com/KeveenMenezes/baton/internal/cli.Version=…").
var Version = "dev"

func init() {
	register(Command{Name: "version", Usage: "version", Summary: "print the version",
		Run: func(args []string, out, _ io.Writer) error {
			if len(args) > 0 {
				return fmt.Errorf("unexpected argument %q (usage: %s version)", args[0], prog())
			}
			_, err := fmt.Fprintln(out, "baton", Version)
			return err
		}})
}
