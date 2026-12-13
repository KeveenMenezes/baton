// Command baton runs epics and tasks with AI role agents: build → check → ship.
package main

import (
	"os"

	"github.com/KeveenMenezes/baton/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
