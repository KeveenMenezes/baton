package memory

import "strings"

// FrontMatter is the value of key in the note's front matter ("" when the note has none or not that key): the
// first line must be "---"; a line "key: value" counts, the spaces after the colon and one pair of surrounding
// quotes dropped.
// Ported from fm_get (dotfiles bin/task).
func FrontMatter(text, key string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return ""
	}
	k := key + ": "
	for _, l := range lines[1:] {
		if l == "---" {
			return ""
		}
		if strings.HasPrefix(l, k) {
			v := strings.TrimLeft(l[len(key)+1:], " ")
			v = strings.TrimPrefix(v, `"`)
			return strings.TrimSuffix(v, `"`)
		}
	}
	return ""
}

// SectionFirstLine is the first line under "## heading" with something besides spaces and tabs, up to the next
// "## " heading or the generated block ("" when none).
// Ported from section_first_line (dotfiles task/epic.sh).
func SectionFirstLine(text, heading string) string {
	h, in := "## "+heading, false
	for _, l := range strings.Split(text, "\n") {
		if !in {
			in = l == h
			continue
		}
		if strings.HasPrefix(l, "## ") || strings.HasPrefix(l, "<!-- auto:start") {
			return ""
		}
		if strings.Trim(l, " \t") != "" {
			return l
		}
	}
	return ""
}
