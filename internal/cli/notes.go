package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The memory notes (TASK.md / EPIC.md): Log entries, rotation, size limits, the block under Next step.
// Ported from cmd_log, cmd_lint (dotfiles bin/task) and memory.py.

func init() {
	register(Command{Name: "log", Usage: `log [<dir|id>] "<text>"`,
		Summary: "a Log entry in TASK.md / EPIC.md (older entries move to LOG.md)", Run: runLog})
	register(Command{Name: "lint", Usage: "lint [<dir|id|note>…] [--all] [--quiet|--brief]",
		Summary: "notes over their size limit, with their biggest sections", Run: runLint})
	register(Command{Name: "rotate", Usage: "rotate [--dry-run] [--keep N] <dir|id|note>…",
		Summary: "move the older Log entries to LOG.md (file, bytes before, after, entries moved)", Run: runRotate})
	register(Command{Name: "next", Usage: "next <dir|id|note> < block",
		Summary: "replace the generated block under Next step with stdin", Run: runNext})
	register(Command{Name: "summary", Usage: "summary --line|--block|--brief <dir|id>",
		Summary: "the task's cycle in words, from its .task files", Run: runSummary})
}

func runLog(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return e.usage(`log [<dir|id>] "<text>"`)
	}
	where := "."
	if len(args) >= 2 {
		where, args = args[0], args[1:]
	}
	n, err := e.st.Note(where, e.cwd)
	if err != nil {
		return err
	}
	return e.st.Log(n, strings.Join(args, " "), host.Now(), e.LogKeep)
}

func runLint(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	mode := memory.LintAll
	var files []string
	for _, a := range args {
		switch a {
		case "--all":
			files = append(files, e.st.Notes()...)
		case "--quiet":
			if mode == memory.LintAll {
				mode = memory.LintQuiet
			}
		case "--brief":
			mode = memory.LintBrief
		default:
			n, err := e.st.Note(a, e.cwd)
			if err != nil {
				return err
			}
			files = append(files, n)
		}
	}
	if len(files) == 0 {
		n, err := e.st.Note(".", e.cwd)
		if err != nil {
			return fmt.Errorf("no TASK.md or EPIC.md here (%s lint --all)", e.Prog)
		}
		files = []string{n}
	}
	over := false
	for _, f := range files {
		txt, err := store.ReadNote(f)
		if err != nil {
			return err
		}
		s, o := memory.Lint(f, txt, e.TaskKB, e.EpicKB, mode)
		if _, err := io.WriteString(out, s); err != nil {
			return err
		}
		over = over || o
	}
	if over {
		return exitCode(1)
	}
	return nil
}

// keepFlag takes "--keep N" out of args.
func keepFlag(args []string, def int) ([]string, int, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] != "--keep" {
			rest = append(rest, args[i])
			continue
		}
		i++
		n, err := strconv.Atoi(value(args, i))
		if err != nil {
			return nil, 0, fmt.Errorf("--keep: a number")
		}
		def = n
	}
	return rest, def, nil
}

func runRotate(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	args, keep, err := keepFlag(args, e.LogKeep)
	if err != nil {
		return err
	}
	dry := false
	var files []string
	for _, a := range args {
		if a == "--dry-run" {
			dry = true
			continue
		}
		n, err := e.st.Note(a, e.cwd)
		if err != nil {
			return err
		}
		files = append(files, n)
	}
	if len(files) == 0 {
		return e.usage("rotate [--dry-run] [--keep N] <dir|id|note>…")
	}
	for _, f := range files {
		r, err := e.st.Rotate(f, keep, dry)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%s\t%d\t%d\t%d\n", f, r.Before, r.After, r.Moved); err != nil {
			return err
		}
	}
	return nil
}

func runNext(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return e.usage("next <dir|id|note> < block")
	}
	n, err := e.st.Note(args[0], e.cwd)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(host.Stdin)
	if err != nil {
		return fmt.Errorf("read the block: %w", err)
	}
	return e.st.Next(n, string(b))
}

func runSummary(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) != 2 {
		return e.usage("summary --line|--block|--brief <dir|id>")
	}
	dir, err := e.dirOf(args[1])
	if err != nil {
		return err
	}
	if !store.HasState(dir) {
		return nil
	}
	s := e.snapshot(dir)
	var txt string
	switch args[0] {
	case "--line":
		txt = s.Line() + "\n"
	case "--block":
		txt = s.Block()
	case "--brief":
		txt = s.Brief() + "\n"
	default:
		return e.usage("summary --line|--block|--brief <dir|id>")
	}
	_, err = io.WriteString(out, txt)
	return err
}
