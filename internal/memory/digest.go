package memory

import "strings"

// EpicDigest is the part of an epic's note a task's session starts with: its "# " title, the first paragraph of
// "## Goal" (prefixed "Goal: ") and the whole "## Shared decisions" section; trailing blank lines taken off.
// Ported from epic_digest (dotfiles task/hooks/session-start.sh).
func EpicDigest(text string) string {
	var out []string
	title, goal := false, false
	sec := ""
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "# ") && !title:
			out = append(out, l, "")
			title = true
		case strings.HasPrefix(l, "## "):
			sec = l
			if strings.HasPrefix(sec, "## Shared decisions") {
				if goal {
					out = append(out, "")
				}
				out = append(out, l)
			}
		case strings.HasPrefix(sec, "## Goal"):
			if strings.TrimSpace(l) != "" {
				if goal {
					out = append(out, l)
				} else {
					out = append(out, "Goal: "+l)
				}
				goal = true
			} else if goal {
				sec = ""
			}
		case strings.HasPrefix(sec, "## Shared decisions"):
			out = append(out, l)
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}
