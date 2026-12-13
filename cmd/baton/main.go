// Command baton runs epics and tasks with AI role agents: build → check → ship.
package main

import (
	"os"
	"path/filepath"

	"github.com/KeveenMenezes/baton/internal/cli"
)

func main() {
	// task is a link to baton (Phase 5c): its messages then name the command the user typed
	if os.Getenv("BATON_PROG") == "" && filepath.Base(os.Args[0]) == "task" {
		_ = os.Setenv("BATON_PROG", "task")
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
