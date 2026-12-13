package memory

import "strings"

// FrontMatter is the value of key in the note's front matter ("" when the note has none or not that key): the
// first line must be "---"; a line "key: value" counts, the spaces after the colon, one pair of surrounding
// quotes and a wikilink's brackets dropped (a vault note's epic is "[[<id>]]", ADR 0007).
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
			return Unlink(strings.TrimSuffix(v, `"`))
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

// SetFrontMatter sets key to value in the note's front matter: every "key: " line is replaced, or the key is
// added before the closing "---"; a note without front matter (or without its closing line) is returned as it is.
// Ported from fm_write set (dotfiles bin/task).
func SetFrontMatter(text, key, value string) string { return writeFrontMatter(text, key, value, false) }

// DelFrontMatter drops every "key: " line of the note's front matter. Ported from fm_write del (dotfiles bin/task).
func DelFrontMatter(text, key string) string { return writeFrontMatter(text, key, "", true) }

func writeFrontMatter(text, key, value string, del bool) string {
	lines := strings.SplitAfter(text, "\n")
	var b strings.Builder
	in, done, k := false, false, key+": "
	for i, l := range lines {
		c := strings.TrimSuffix(l, "\n")
		switch {
		case i == 0 && c == "---":
			in = true
		case in && c == "---":
			if !done && !del {
				b.WriteString(k + value + "\n")
			}
			in = false
		case in && strings.HasPrefix(c, k):
			if !del {
				b.WriteString(k + value + "\n")
			}
			done = true
			continue
		}
		b.WriteString(l)
	}
	return b.String()
}
