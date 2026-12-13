package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The golden files come from dotfiles task/memory.py run on the same notes (testdata/gen.py): the port must give
// the same bytes. Each case below mirrors one memory.py command line of gen.py's CASES.

var at = time.Date(2026, 12, 12, 15, 4, 0, 0, time.Local)

const existingLog = "# Log — t\n\nexisting\n"

const block = "<!-- auto:start: generated -->\n- stage check\n- todo a1: x\n<!-- auto:end -->\n"

type result struct{ note, log, out string }

// logFile mimics the store: entries are appended to LOG.md, with its header when the file is new.
func logFile(old string, hadLog bool, r Rotation) string {
	if r.Count == 0 {
		return old
	}
	if !hadLog {
		old = LogHeader("t", "TASK.md")
	}
	return old + r.Moved
}

func run(name, text, c string) result {
	switch c {
	case "log", "log-haslog", "log-keep3":
		hasLog, keep, entry := c == "log-haslog", Keep, "new entry"
		if c == "log-haslog" {
			entry = "new entry\nsecond line\n"
		}
		if c == "log-keep3" {
			keep, entry = 3, "kept"
		}
		old := ""
		if hasLog {
			old = existingLog
		}
		text = Append(text, entry, at, hasLog)
		r := Rotate(text, keep, hasLog)
		return result{r.Text, logFile(old, hasLog, r), "rc 0\n"}
	case "rotate2", "rotate2-dry":
		r := Rotate(text, 2, false)
		out := fmt.Sprintf("NOTE\t%d\t%d\t%d\nrc 0\n", len(text), len(r.Text), r.Count)
		if c == "rotate2-dry" {
			return result{text, "", out}
		}
		return result{r.Text, logFile("", false, r), out}
	case "rotate0":
		r := Rotate(text, 0, true)
		return result{r.Text, existingLog, fmt.Sprintf("NOTE\t%d\t%d\t%d\nrc 0\n", len(text), len(r.Text), r.Count)}
	case "next", "next-empty":
		b := block
		if c == "next-empty" {
			b = ""
		}
		if n, ok := Next(text, b); ok {
			text = n
		}
		return result{text, "", "rc 0\n"}
	case "lint", "lint-brief":
		mode := LintAll
		if c == "lint-brief" {
			mode = LintBrief
		}
		path := "dir/TASK.md"
		if name == "EPIC" {
			path = "dir/EPIC.md"
		}
		out, over := Lint(path, text, TaskKB, EpicKB, mode)
		out = strings.ReplaceAll(out, path, "NOTE")
		rc := 0
		if over {
			rc = 1
		}
		return result{text, "", out + fmt.Sprintf("rc %d\n", rc)}
	}
	panic(c)
}

func TestGolden(t *testing.T) {
	cases := []string{"log", "log-haslog", "log-keep3", "rotate2", "rotate2-dry", "rotate0", "next", "next-empty", "lint", "lint-brief"}
	notes, _ := filepath.Glob("testdata/in/*.md")
	notes = append(notes, "testdata/epic/EPIC.md")
	for _, n := range notes {
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(n), ".md")
		for _, c := range cases {
			t.Run(name+"."+c, func(t *testing.T) {
				got := run(name, string(src), c)
				g := filepath.Join("testdata", "golden", name+"."+c)
				want := func(ext string) string { b, _ := os.ReadFile(g + ext); return string(b) }
				if w := want(".md"); got.note != w {
					t.Errorf("note:\n--- got\n%s\n--- want\n%s", got.note, w)
				}
				if w := want(".log"); got.log != w {
					t.Errorf("LOG.md:\n--- got\n%s\n--- want\n%s", got.log, w)
				}
				if w := want(".out"); got.out != w {
					t.Errorf("output: got %q want %q", got.out, w)
				}
			})
		}
	}
}

func TestEntry(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"one", []string{"- 2026-12-12 15:04 one\n"}},
		{"  a\nb  \n", []string{"- 2026-12-12 15:04 a\n", "  b\n"}},
		{"  \n ", nil},
	}
	for _, tt := range tests {
		if got := Entry(tt.in, at); strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("Entry(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFirstLine(t *testing.T) {
	tests := []struct{ in, want string }{
		{"## Next step\n\nGo on.\n\n## Log\n", "Go on."},
		{"## Next step\n<!-- auto:start x -->\n- stage build\n<!-- auto:end -->\n", ""},
		{"## Context\nx\n", ""},
	}
	for _, tt := range tests {
		if got := FirstLine(tt.in); got != tt.want {
			t.Errorf("FirstLine(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
