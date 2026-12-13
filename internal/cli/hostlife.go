package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	// Line asks a question on the terminal and returns the line typed (ok false when there is none).
	Line func(question string, errw io.Writer) (string, bool)
	// Spawn runs this binary with args in its own session, stdin from /dev/null, its output appended to log.
	Spawn func(log string, args ...string) error
	// Clip copies text to the clipboard (the PR nudge, which the user sends).
	Clip func(text string) error
}

var life = Life{TTY: func() bool { return isTerminal(os.Stdin) }, Line: ttyLine, Spawn: spawnSelf, Clip: clip}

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

func ttyLine(q string, errw io.Writer) (string, bool) {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return "", false
	}
	defer func() { _ = tty.Close() }()
	fmt.Fprint(errw, q)
	a, err := bufio.NewReader(tty).ReadString('\n')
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
