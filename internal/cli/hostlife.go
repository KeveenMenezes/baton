package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// Life is what the life-cycle commands take from the process besides host: whether a person is at the terminal,
// a line typed there (the wizard) and a detached run of this binary (the tracker start that task new leaves in the
// background). Tests swap life for a fake.
type Life struct {
	// TTY says whether stdin is a terminal (the bash `-t 0`).
	TTY func() bool
	// Line asks a question and returns the line read from stdin (ok false when there is none).
	Line func(question string, errw io.Writer) (string, bool)
	// Spawn runs this binary with args in its own session, stdin from /dev/null, its output appended to log.
	Spawn func(log string, args ...string) error
	// Clip copies text to the clipboard (the PR nudge, which the user sends).
	Clip func(text string) error
	// Pick shows options in fzf and returns the line chosen; ran false when there is no fzf (the caller asks for a
	// number instead). Nil: no fzf.
	Pick func(prompt string, options []string) (choice string, ran bool)
	// Survive keeps this command running when the pane it was started from closes under it (nil: nothing to do).
	Survive func()
}

var life = Life{TTY: func() bool { return isTerminal(os.Stdin) }, Line: ttyLine, Spawn: spawnSelf, Clip: clip, Pick: fzfPick, Survive: survive}

// survive ignores the hangup of a closed pane and writes to it that no one reads.
func survive() { signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE) }

// clip pipes text to TASK_CLIP (a command line), else to the system's clipboard tool: pbcopy (macOS), wl-copy
// (Wayland) or xclip. Ported from pr_drafts' ${TASK_CLIP:-pbcopy} (dotfiles task/cycle.sh).
func clip(text string) error {
	argv := strings.Fields(os.Getenv("TASK_CLIP"))
	if len(argv) == 0 {
		for _, c := range [][]string{{"pbcopy"}, {"wl-copy"}, {"xclip", "-selection", "clipboard"}} {
			if _, err := exec.LookPath(c[0]); err == nil && (c[0] != "wl-copy" || os.Getenv("WAYLAND_DISPLAY") != "") {
				argv = c
				break
			}
		}
	}
	if len(argv) == 0 {
		return fmt.Errorf("no clipboard tool (set TASK_CLIP)")
	}
	c := exec.Command(argv[0], argv[1:]...)
	c.Stdin = strings.NewReader(text)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w %s", argv[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// fzfPick runs TASK_FZF, else fzf when it is installed, over options (one a line); Esc picks nothing.
// Ported from the "${TASK_FZF:-fzf}" pickers (dotfiles bin/task).
func fzfPick(prompt string, options []string) (string, bool) {
	bin := os.Getenv("TASK_FZF")
	if bin == "" {
		if _, err := exec.LookPath("fzf"); err != nil {
			return "", false
		}
		bin = "fzf"
	}
	c := exec.Command(bin, "--prompt", prompt+" › ", "--height", "40%", "--layout=reverse")
	c.Stdin, c.Stderr = strings.NewReader(strings.Join(options, "\n")+"\n"), os.Stderr
	out, err := c.Output()
	if err != nil {
		return "", true
	}
	return strings.TrimRight(string(out), "\r\n"), true
}

// stdin is read through one buffer: the lines a form reads one after another come from the same reader.
var stdin = bufio.NewReader(os.Stdin)

// ttyLine reads a line from stdin, as the bash `read -rep` (a pipe works too: the e2e types the form that way).
// Ported from form_read (dotfiles bin/task).
func ttyLine(q string, errw io.Writer) (string, bool) {
	fmt.Fprint(errw, q)
	a, err := stdin.ReadString('\n')
	if err != nil && a == "" {
		return "", false
	}
	return strings.TrimRight(a, "\r\n"), true
}

// spawnSelf: closing the popup task new ran in does not kill what it left running.
// Ported from tracker_start_bg (dotfiles bin/task).
func spawnSelf(log string, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate baton: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(log), err)
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", log, err)
	}
	defer func() { _ = f.Close() }()
	c := exec.Command(self, args...)
	c.Stdout, c.Stderr = f, f
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("start %s: %w", self, err)
	}
	return c.Process.Release()
}
