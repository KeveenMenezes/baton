package memory

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Size limits of a note, in KB (TASK_MD_MAX_KB / EPIC_MD_MAX_KB override them).
const (
	TaskKB = 12
	EpicKB = 10
)

// Section is one "## " section of a note and its size in bytes (heading line included).
type Section struct {
	Bytes   int
	Heading string
}

// Sections lists the note's sections, biggest first (ties: heading descending, as Python sorts the tuples).
func Sections(text string) []Section {
	var out []Section
	var cur *Section
	n := 0
	for _, l := range Lines(text) {
		if head.MatchString(l) {
			if cur != nil {
				cur.Bytes = n
				out = append(out, *cur)
			}
			cur, n = &Section{Heading: strings.TrimSpace(l[3:])}, 0
		}
		n += len(l)
	}
	if cur != nil {
		cur.Bytes = n
		out = append(out, *cur)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Heading > out[j].Heading
	})
	return out
}

// LintMode is how much Lint prints.
type LintMode int

// The modes: every file, only the ones over the limit, or one short sentence per file over it (for a hook).
const (
	LintAll LintMode = iota
	LintQuiet
	LintBrief
)

// Lint checks one note against its limit (the epic limit for an epic's note: EPIC.md, or epics/<id>/<id>.md) and returns what to print
// ("" when nothing) and whether it is over.
// Ported from cmd_lint (dotfiles task/memory.py).
func Lint(path, text string, taskKB, epicKB int, mode LintMode) (string, bool) {
	size := len(text)
	limit := taskKB * 1024
	if IsEpicNote(filepath.ToSlash(path)) {
		limit = epicKB * 1024
	}
	kb := float64(size) / 1024
	if size <= limit {
		if mode != LintAll {
			return "", false
		}
		return fmt.Sprintf("ok   %5.1f KB  %s\n", kb, path), false
	}
	secs := Sections(text)
	if len(secs) > 3 {
		secs = secs[:3]
	}
	top := make([]string, len(secs))
	for i, s := range secs {
		top[i] = fmt.Sprintf("%s %.1f KB", s.Heading, float64(s.Bytes)/1024)
	}
	if mode == LintBrief {
		return fmt.Sprintf("%s is %.1f KB (limit %d KB; biggest: %s)\n", filepath.Base(path), kb, limit/1024, strings.Join(top, ", ")), true
	}
	return fmt.Sprintf("over %5.1f KB (limit %d KB)  %s — biggest: %s\n", kb, limit/1024, path, strings.Join(top, ", ")), true
}
