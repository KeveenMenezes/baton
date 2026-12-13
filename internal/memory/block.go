package memory

import "strings"

// The generated blocks of a note: the repositories of a task, the tasks of an epic.
const (
	ReposStart = "<!-- repos:start -->"
	ReposEnd   = "<!-- repos:end -->"
	TasksStart = tasksStart
	TasksEnd   = tasksEnd
)

// SetBlock replaces the lines between the line holding start and the next line holding end with lines (each one a
// line, without its newline); a text without start is returned as it is. A start with no end drops the rest, as
// the bash awk does.
// Ported from refresh_repos_block and refresh_epic_block (dotfiles bin/task, task/epic.sh).
func SetBlock(text, start, end string, lines []string) string {
	if !strings.Contains(text, start) {
		return text
	}
	in := strings.SplitAfter(text, "\n")
	var b strings.Builder
	skip := false
	for _, l := range in {
		switch {
		case strings.Contains(l, start):
			b.WriteString(l)
			if !strings.HasSuffix(l, "\n") {
				b.WriteByte('\n')
			}
			for _, x := range lines {
				b.WriteString(x + "\n")
			}
			skip = true
			continue
		case strings.Contains(l, end):
			skip = false
		}
		if !skip {
			b.WriteString(l)
		}
	}
	return b.String()
}
