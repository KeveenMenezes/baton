package cli

import (
	"bytes"
	"io"
	"os"
	"strings"

	"github.com/KeveenMenezes/baton/internal/tui"
)

// quietVar makes a command print one status line on stderr: the screens set it for the actions they run off screen,
// where only that line is shown (actionsWith).
const quietVar = "BATON_QUIET"

// Run runs a command line and returns the process exit code. Its stderr has colors only on a terminal and, with
// BATON_QUIET=1, is one status line.
func Run(args []string, out, errw io.Writer) int {
	if host.Getenv(quietVar) != "1" {
		if f, ok := errw.(*os.File); ok && isTerminal(f) {
			return dispatch(args, out, errw)
		}
		return dispatch(args, out, plainWriter{errw})
	}
	if host.Unsetenv != nil {
		host.Unsetenv(quietVar) // for this command only: an agent or a multiplexer it starts is not quiet
	}
	q := &quietWriter{}
	code := dispatch(args, out, q)
	q.flush(code, out, errw)
	return code
}

// plainWriter drops the colors of what goes to a file, a pipe or an agent's shell.
type plainWriter struct{ w io.Writer }

func (p plainWriter) Write(b []byte) (int, error) {
	if _, err := io.WriteString(p.w, tui.Strip(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// rawWriter is the stream under a plainWriter: what a child process gets, so that no pipe stands between them.
func rawWriter(w io.Writer) io.Writer {
	if p, ok := w.(plainWriter); ok {
		return p.w
	}
	return w
}

// quietWriter keeps a command's stderr until it ends.
type quietWriter struct{ buf bytes.Buffer }

func (q *quietWriter) Write(b []byte) (int, error) { return q.buf.Write(b) }

// flush writes the status line. A failed command: its error, then the
// warnings. Else the warnings, then the last info. The other lines (the commands mux none prints for the user to
// run) are output, not status: they go to out.
func (q *quietWriter) flush(code int, out, errw io.Writer) {
	var warns, rest []string
	info := ""
	for _, l := range strings.Split(tui.Strip(q.buf.String()), "\n") {
		switch {
		case strings.TrimSpace(l) == "":
		case strings.HasPrefix(l, "! "):
			warns = append(warns, strings.TrimPrefix(l, "! "))
		case strings.HasPrefix(l, "▸ "):
			info = strings.TrimPrefix(l, "▸ ")
		default:
			rest = append(rest, l)
		}
	}
	var parts []string
	if n := len(rest); n > 0 && (code != 0 || len(warns) == 0 && info == "") {
		from := n - 1
		for i, l := range rest {
			if code != 0 && strings.HasPrefix(l, prog()+": ") { // an error may take more than one line
				from = i
				break
			}
		}
		parts, rest = append(parts, strings.Join(strings.Fields(strings.Join(rest[from:], " ")), " ")), rest[:from]
	}
	mark := ""
	if len(parts) == 0 && len(warns) > 0 {
		mark = "! "
	}
	parts = append(parts, warns...)
	if info != "" && (code == 0 || len(parts) == 0) {
		if len(parts) == 0 {
			mark = "▸ "
		}
		parts = append(parts, info)
	}
	for _, l := range rest {
		_, _ = io.WriteString(out, l+"\n")
	}
	if len(parts) > 0 {
		_, _ = io.WriteString(errw, mark+strings.Join(parts, " · ")+"\n")
	}
}
