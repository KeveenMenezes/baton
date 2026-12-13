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
// A key Obsidian rewrote as a bare "key:" (an empty value) or a block list ("key:" and indented "- item" lines) is
// replaced whole, so the note never gets the key twice.
// Ported from fm_write set (dotfiles bin/task).
func SetFrontMatter(text, key, value string) string { return writeFrontMatter(text, key, value, false) }

// DelFrontMatter drops every "key: " line of the note's front matter. Ported from fm_write del (dotfiles bin/task).
func DelFrontMatter(text, key string) string { return writeFrontMatter(text, key, "", true) }

func writeFrontMatter(text, key, value string, del bool) string {
	lines := strings.SplitAfter(text, "\n")
	var b strings.Builder
	in, done, skip, k := false, false, false, key+": "
	for i, l := range lines {
		c := strings.TrimSuffix(l, "\n")
		if skip && in && continuation(c) {
			continue // the old value's block list items
		}
		skip = false
		switch {
		case i == 0 && c == "---":
			in = true
		case in && c == "---":
			if !done && !del {
				b.WriteString(k + value + "\n")
			}
			in = false
		case in && isKey(c, key):
			if !del && !done {
				b.WriteString(k + value + "\n")
			}
			done, skip = true, true
			continue
		}
		b.WriteString(l)
	}
	return b.String()
}

// isKey says whether a front matter line holds key: "key: value" or a bare "key:" (empty, or a block list).
func isKey(line, key string) bool { return strings.HasPrefix(line, key+": ") || line == key+":" }

// continuation says whether a front matter line belongs to the key above it: a block list item or an indented line.
func continuation(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "- ") || line == "-"
}

// HasFrontMatterBlock says whether the note starts with a front matter ("---" … "---").
func HasFrontMatterBlock(text string) bool {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return false
	}
	for _, l := range lines[1:] {
		if l == "---" {
			return true
		}
	}
	return false
}

// HasFrontMatter says whether the note's front matter has key, even with an empty value ("stage: \"\"").
func HasFrontMatter(text, key string) bool {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return false
	}
	for _, l := range lines[1:] {
		if l == "---" {
			return false
		}
		if strings.HasPrefix(l, key+": ") || l == key+":" {
			return true
		}
	}
	return false
}

// Exits are the stages a task's status reads as done (ADR 0008).
func exitStage(s string) bool { return s == "done" || s == "discarded" }

// TaskStatus is a task's status as the readers knew it (active, done, closed): a note with "stage:" in its front
// matter (ADR 0008) is closed when it has a "closed:" date, done on an exit stage (done, discarded) and active
// otherwise; an older note keeps its "status:" as it is (active, ativa, done, closed, encerrada).
// Ported from task_status (dotfiles bin/task).
func TaskStatus(text string) string {
	if !HasFrontMatter(text, "stage") {
		return FrontMatter(text, "status")
	}
	switch {
	case FrontMatter(text, "closed") != "":
		return "closed"
	case exitStage(FrontMatter(text, "stage")):
		return "done"
	}
	return "active"
}

// OpenTask says whether a task counts as open (status active, or the older ativa).
func OpenTask(text string) bool {
	s := TaskStatus(text)
	return s == "active" || s == "ativa"
}

// TaskStage is a task's stage: the front matter's "stage:" when it has one; else (an older note) its state.json
// stage, done for a task whose status says done or closed (discarded when the state already says so).
func TaskStage(text, stateStage string) string {
	if HasFrontMatter(text, "stage") {
		return FrontMatter(text, "stage")
	}
	switch FrontMatter(text, "status") {
	case "done", "closed", "encerrada":
		if stateStage == "discarded" || stateStage == "descartada" {
			return "discarded"
		}
		return "done"
	}
	return stateStage
}

// StageValue is how a stage is written in the front matter: the name, or "" quoted for a task without a stage yet.
func StageValue(s string) string {
	if s == "" {
		return `""`
	}
	return s
}

// SetTaskStage writes the stage in a task's front matter and drops the older "status:" (ADR 0008).
// An older note's "status:" line becomes the "stage:" line, in its place.
func SetTaskStage(text, stage string) string {
	if !HasFrontMatter(text, "stage") && HasFrontMatter(text, "status") {
		text = SetFrontMatter(text, "status", "\x00")
		text = strings.Replace(text, "\nstatus: \x00\n", "\nstage: \x00\n", 1)
	}
	return DelFrontMatter(SetFrontMatter(text, "stage", StageValue(stage)), "status")
}
