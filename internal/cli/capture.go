package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
)

func init() {
	register(Command{Name: "capture", Usage: "capture [text…]",
		Summary: "note a thought: in the Log of the task of this folder, else in the space's inbox (no text: asks)",
		Run:     runCapture})
	portedHere("capture")
}

// runCapture: ported from cmd_capture (dotfiles bin/task). The folder is herdr's active pane's when it says so
// (the capture popup), else this one.
func runCapture(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	text := strings.Join(args, " ")
	if text == "" && life.TTY() {
		text, _ = life.Line("capture › ", e.errw)
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	dir := host.Getenv("HERDR_ACTIVE_PANE_CWD")
	if dir == "" {
		dir = e.cwd
	}
	if r, err := e.st.Task(".", dir); err == nil {
		if b := lifeVCS(e).Branch(dir); b != "" {
			text = "[" + b + "] " + text
		}
		e.logTask(r, text)
		e.info("noted in the log of " + board.Label(r.ID))
		return nil
	}
	file := e.inboxFor(dir)
	if file == "" {
		return fmt.Errorf("no inbox: no space configured")
	}
	line := fmt.Sprintf("- [ ] %s %s  _(%s)_", host.Now().Format("2006-01-02 15:04"), text, e.tilde(dir))
	if err := e.st.AppendInbox(file, line); err != nil {
		return err
	}
	e.info("noted in " + e.tilde(file))
	return nil
}

// inboxFor is the inbox of the space whose inbox folder holds dir (the deepest one), else the personal space's (the last one when
// there is no space named personal). Ported from cmd_capture (TASK_INBOX, TASK_PERSONAL_INBOX).
func (e *env) inboxFor(dir string) string {
	best := ""
	for _, in := range e.Life.Inboxes {
		if d := filepath.Dir(in); (dir == d || strings.HasPrefix(dir, d+string(filepath.Separator))) && len(in) > len(best) {
			best = in
		}
	}
	if best != "" {
		return best
	}
	if i := e.spaceIndex("personal"); i >= 0 {
		return at(e.Life.Inboxes, i)
	}
	if n := len(e.Life.Inboxes); n > 0 {
		return e.Life.Inboxes[n-1]
	}
	return ""
}
