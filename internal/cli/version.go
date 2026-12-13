package cli

import (
	"fmt"
	"io"
)

// Version is set at build time (-ldflags "-X github.com/KeveenMenezes/baton/internal/cli.Version=…").
var Version = "dev"

func init() {
	register(Command{Name: "version", Usage: "version", Summary: "print the version",
		Run: func(_ []string, out, _ io.Writer) error { _, err := fmt.Fprintln(out, "baton", Version); return err }})
}
