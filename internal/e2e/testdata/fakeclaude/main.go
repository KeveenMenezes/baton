// Command fakeclaude stands in for Claude Code in baton's end-to-end tests and in the clean Linux run
// (test/linux-clean): it fires the hooks a real session fires (`baton hook agent-state`: SessionStart, then
// UserPromptSubmit and Stop around each prompt, SessionEnd at the end) and, with FAKE_CLAUDE_ACT=1, does the part of
// the role its briefing names with baton's own commands, as an agent would.
//
// It reads prompts from stdin: a line each, or, on a terminal (a tmux pane), the keys up to Enter in raw mode, so a
// long briefing pasted in one go is not cut by the terminal's line limit. Under testdata/, so `go build ./...`
// leaves it out; build it with `go build -o claude ./internal/e2e/testdata/fakeclaude`.
//
// Environment: FAKE_CLAUDE_LOG (a file: each start and prompt, one line), FAKE_CLAUDE_ACT=1 (act on briefings),
// FAKE_CLAUDE_BATON (the baton binary; default baton on PATH).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"golang.org/x/term"
)

var (
	session            = "fake-session"
	batonCmd           = "baton"
	out      io.Writer = os.Stdout
	nl                 = "\n"
)

func main() {
	for i, a := range os.Args[1:] {
		if (a == "--session-id" || a == "--resume") && i+2 < len(os.Args) {
			session = os.Args[i+2]
		}
	}
	if b := os.Getenv("FAKE_CLAUDE_BATON"); b != "" {
		batonCmd = b
	}
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		if st, err := term.MakeRaw(fd); err == nil {
			defer func() { _ = term.Restore(fd, st) }()
			nl = "\r\n"
		}
	}
	hook("SessionStart")
	logf("%s start %s", os.Getenv("BATON_AGENT"), session)
	fmt.Fprintf(out, "fake claude %s ready%s", session, nl)
	r := bufio.NewReader(os.Stdin)
	var line []byte
	for {
		b, err := r.ReadByte()
		if err == nil && b != '\r' && b != '\n' {
			if b == 3 || b == 4 { // ctrl+c, ctrl+d in raw mode
				break
			}
			line = append(line, b)
			continue
		}
		if p := clean(line); p != "" {
			prompt(p)
		}
		line = line[:0]
		if err != nil {
			break
		}
	}
	hook("SessionEnd")
}

// clean drops the bracketed paste markers and the spaces around the prompt.
func clean(b []byte) string {
	b = bytes.ReplaceAll(b, []byte("\x1b[200~"), nil)
	b = bytes.ReplaceAll(b, []byte("\x1b[201~"), nil)
	return strings.TrimSpace(string(b))
}

var briefing = regexp.MustCompile(`^Task (\S+), (build|plan-approved|check|test|ship)\.`)

func prompt(p string) {
	hook("UserPromptSubmit")
	logf("%s: %s", os.Getenv("BATON_AGENT"), cut(p, 160))
	fmt.Fprintf(out, "> %s%s", cut(p, 60), nl)
	if m := briefing.FindStringSubmatch(p); m != nil && os.Getenv("FAKE_CLAUDE_ACT") == "1" {
		act(m[2])
	}
	hook("Stop")
}

// act does the role's part: what a real agent ends its turn with.
func act(what string) {
	var steps [][]string
	switch what {
	case "build":
		steps = [][]string{
			{"accept", ".", "add", "the fake works", "--step", "run it"},
			{"ready", ".", "build", "--note", "plan: fake", "--check", "yes: e2e"},
		}
	case "plan-approved":
		steps = [][]string{{"log", ".", "fake: built"}, {"ready", ".", "check", "--note", "built"}}
	case "check":
		steps = [][]string{{"ready", ".", "check", "--note", "review done"}}
	case "test":
		steps = [][]string{
			{"accept", ".", "pass", "a1", "--note", "fake evidence"},
			{"ready", ".", "ship", "--note", "evidence"},
		}
	}
	for _, s := range steps {
		c := exec.Command(batonCmd, s...)
		b, err := c.CombinedOutput()
		logf("%s: $ baton %s → %v %s", os.Getenv("BATON_AGENT"), strings.Join(s, " "), err, cut(strings.TrimSpace(string(b)), 200))
	}
}

func hook(name string) {
	ev, _ := json.Marshal(map[string]string{"hook_event_name": name, "session_id": session, "cwd": cwd()})
	c := exec.Command(batonCmd, "hook", "agent-state")
	c.Stdin = bytes.NewReader(ev)
	if b, err := c.CombinedOutput(); err != nil || len(b) > 0 {
		logf("hook %s: %v %s", name, err, b)
	}
}

func cwd() string {
	d, _ := os.Getwd()
	return d
}

func logf(format string, a ...any) {
	f := os.Getenv("FAKE_CLAUDE_LOG")
	if f == "" {
		return
	}
	w, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer w.Close()
	fmt.Fprintf(w, format+"\n", a...)
}

func cut(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
