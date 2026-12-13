package memory

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Keep is how many Log entries a note keeps by default (TASK_LOG_KEEP overrides it).
const Keep = 8

// Pointer is the line the Log section of a TASK.md or EPIC.md gets once older entries live in LOG.md.
var Pointer = PointerTo(LogFile)

// PointerTo is the pointer line to the log file named ref (LogRef: "LOG.md", or "[[<id>.log]]" in a vault).
func PointerTo(ref string) string {
	return "Older entries: " + ref + " (`task log` adds one and moves the oldest there)."
}

var pointerLine = regexp.MustCompile("^Older entries: \\S+ \\(`task log` adds one and moves the oldest there\\)\\.$")

// LogFile is the name of the file older entries of a TASK.md or EPIC.md move to, next to the note.
const LogFile = "LOG.md"

// LogName is the log file of the note named note (a file name or path): LOG.md beside a TASK.md or EPIC.md,
// <id>.log.md beside a vault note <id>.md (ADR 0007).
func LogName(note string) string {
	switch b := path.Base(note); b {
	case "TASK.md", "EPIC.md":
		return LogFile
	default:
		return strings.TrimSuffix(b, ".md") + ".log.md"
	}
}

// LogRef is how the note's pointer line names its log file: LOG.md, or a wikilink in a vault ("[[<id>.log]]").
func LogRef(note string) string {
	n := LogName(note)
	if n == LogFile {
		return n
	}
	return "[[" + strings.TrimSuffix(n, ".md") + "]]"
}

// IsEpicNote says whether the note is an epic's: EPIC.md, or <id>.md in a vault's epics/<id>/.
func IsEpicNote(note string) bool {
	b, d := path.Base(note), path.Dir(note)
	return b == "EPIC.md" || (b == path.Base(d)+".md" && path.Base(path.Dir(d)) == "epics")
}

// Unlink is a front-matter value without its wikilink brackets: "[[x]]" and "[[x|label]]" → "x"; other values as
// they are (an epic is written "[[<id>]]" in a vault, a plain id before).
func Unlink(v string) string {
	if strings.HasPrefix(v, "[[") && strings.HasSuffix(v, "]]") {
		v = v[2 : len(v)-2]
		if i := strings.IndexByte(v, '|'); i >= 0 {
			v = v[:i]
		}
	}
	return v
}

// Markers of the generated block under "## Next step".
const (
	AutoStart = "<!-- auto:start"
	AutoEnd   = "<!-- auto:end"
)

var (
	head    = regexp.MustCompile(`^## `)
	logHead = regexp.MustCompile(`^## Log\s*$`)
	nextHd  = regexp.MustCompile(`^## Next step\s*$`)
	dated   = regexp.MustCompile(`^- \d{4}-\d{2}-\d{2}[ :]`)
)

// Lines splits text into lines that keep their "\n" (the last one may have none).
func Lines(text string) []string {
	if text == "" {
		return nil
	}
	ls := strings.SplitAfter(text, "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	return ls
}

func isBlank(l string) bool { return strings.TrimSpace(l) == "" }

type entry []string

// strays takes out the dated entries an older ">>TASK.md" appended under the repos block of a section that follows
// the Log; they belong to the Log, in their order.
func strays(lines []string) (out []string, found []entry) {
	after := false
	for _, l := range lines {
		switch {
		case head.MatchString(l):
			after = false
		case strings.Contains(l, "<!-- repos:end -->"):
			after = true
		case after && dated.MatchString(l):
			found = append(found, entry{l})
			continue
		}
		out = append(out, l)
	}
	return out, found
}

type parts struct {
	before, preamble []string
	entries          []entry
	trailer, after   []string
}

// split cuts the Log section into parts; ok is false when the note has none.
func split(lines []string) (p parts, ok bool) {
	lines, movedIn := strays(lines)
	start := -1
	for i, l := range lines {
		if logHead.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return p, false
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if head.MatchString(lines[i]) {
			end = i
			break
		}
	}
	body := lines[start+1 : end]
	first := len(body)
	for i, l := range body {
		if strings.HasPrefix(l, "- ") {
			first = i
			break
		}
	}
	for _, l := range body[:first] {
		if !isBlank(l) && !pointerLine.MatchString(strings.TrimSpace(l)) {
			p.preamble = append(p.preamble, l)
		}
	}
	for _, l := range body[first:] {
		if strings.HasPrefix(l, "- ") || len(p.entries) == 0 {
			p.entries = append(p.entries, entry{l})
		} else {
			p.entries[len(p.entries)-1] = append(p.entries[len(p.entries)-1], l)
		}
	}
	if len(movedIn) > 0 { // by day (stable): they were appended at the end of the file whatever the Log held then
		p.entries = append(p.entries, movedIn...)
		key := func(e entry) string {
			if dated.MatchString(e[0]) {
				return runes(e[0], 2, 12)
			}
			return ""
		}
		sort.SliceStable(p.entries, func(i, j int) bool { return key(p.entries[i]) < key(p.entries[j]) })
	}
	if n := len(p.entries); n > 0 {
		last := p.entries[n-1]
		for len(last) > 1 && isBlank(last[len(last)-1]) {
			p.trailer = append([]string{last[len(last)-1]}, p.trailer...)
			last = last[:len(last)-1]
		}
		p.entries[n-1] = last
	} else if end < len(lines) {
		p.trailer = []string{"\n"}
	}
	if end < len(lines) && len(p.trailer) == 0 {
		p.trailer = []string{"\n"}
	}
	p.before = append([]string{}, lines[:start+1]...)
	p.after = append([]string{}, lines[end:]...)
	return p, true
}

// runes is Python's s[i:j] on code points.
func runes(s string, i, j int) string {
	r := []rune(s)
	if i > len(r) {
		i = len(r)
	}
	if j > len(r) {
		j = len(r)
	}
	return string(r[i:j])
}

// rebuild joins the parts back; ref, when not "", is the log file the pointer line names.
func (p parts) rebuild(ref string) []string {
	out := append([]string{}, p.before...)
	out = append(out, p.preamble...)
	if ref != "" {
		out = append(out, PointerTo(ref)+"\n")
	}
	for _, e := range p.entries {
		out = append(out, e...)
	}
	if n := len(out); n > 0 && !strings.HasSuffix(out[n-1], "\n") {
		out[n-1] += "\n"
	}
	out = append(out, p.trailer...)
	return append(out, p.after...)
}

func withNewline(lines []string) []string {
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	return lines
}

// Entry formats text as a Log entry stamped at: "- 2006-01-02 15:04 first line", the next lines indented.
func Entry(text string, at time.Time) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var e []string
	for i, l := range strings.Split(text, "\n") {
		if i == 0 {
			e = append(e, fmt.Sprintf("- %s %s\n", at.Format("2006-01-02 15:04"), l))
		} else {
			e = append(e, "  "+l+"\n")
		}
	}
	return e
}

// Append adds a Log entry to a TASK.md or EPIC.md (a Log section is created at the end when there is none). hasLog
// says whether the log file exists (the Log then carries the pointer line). Rotate runs after it.
func Append(text, entryText string, at time.Time, hasLog bool) string {
	return AppendLog(text, entryText, at, LogFile, hasLog)
}

// AppendLog is Append for a note whose log file the pointer names ref (LogRef).
func AppendLog(text, entryText string, at time.Time, ref string, hasLog bool) string {
	lines := withNewline(Lines(text))
	e := Entry(entryText, at)
	p, ok := split(lines)
	if !ok {
		if n := len(lines); n > 0 && !isBlank(lines[n-1]) {
			lines = append(lines, "\n")
		}
		lines = append(lines, "## Log\n")
		lines = append(lines, e...)
		return strings.Join(lines, "")
	}
	p.entries = append(p.entries, e)
	if !hasLog {
		ref = ""
	}
	return strings.Join(p.rebuild(ref), "")
}

// Rotation is what Rotate did: the note's new text and the entries to append to the log file, in order.
type Rotation struct {
	Text  string
	Moved string // lines to append to the log file ("" when none)
	Count int    // entries moved
}

// Rotate keeps the newest keep entries of the Log of a TASK.md or EPIC.md (keep <= 0 keeps them all) and moves the
// older ones out. hasLog says whether the log file exists already. A note without a Log section comes back as it is.
func Rotate(text string, keep int, hasLog bool) Rotation {
	return RotateLog(text, keep, LogFile, hasLog)
}

// RotateLog is Rotate for a note whose log file the pointer names ref (LogRef).
func RotateLog(text string, keep int, ref string, hasLog bool) Rotation {
	p, ok := split(Lines(text))
	if !ok {
		return Rotation{Text: text}
	}
	var moved []entry
	if keep > 0 && len(p.entries) > keep {
		moved = p.entries[:len(p.entries)-keep]
	}
	p.entries = p.entries[len(moved):]
	var b strings.Builder
	for _, e := range moved {
		for _, l := range e {
			b.WriteString(l)
			if !strings.HasSuffix(l, "\n") {
				b.WriteString("\n")
			}
		}
	}
	if !hasLog && len(moved) == 0 {
		ref = ""
	}
	return Rotation{Text: strings.Join(p.rebuild(ref), ""), Moved: b.String(), Count: len(moved)}
}

// LogHeader is the head of a fresh log file for the note fileName in the folder dirName.
func LogHeader(dirName, fileName string) string {
	return fmt.Sprintf("# Log — %s\n\nOlder entries of %s's Log, oldest first. Not imported into sessions.\n\n", dirName, fileName)
}

// Next puts block (the generated part of "## Next step", markers included) under the agent's own lines, replacing
// the old one; an empty block removes it. ok is false when the note has no Next step section.
func Next(text, block string) (string, bool) {
	var blk []string
	if strings.TrimSpace(block) != "" {
		for _, l := range strings.Split(strings.Trim(block, "\n"), "\n") {
			blk = append(blk, l+"\n")
		}
	}
	lines := withNewline(Lines(text))
	start := -1
	for i, l := range lines {
		if nextHd.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return text, false
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if head.MatchString(lines[i]) {
			end = i
			break
		}
	}
	var body []string
	inside := false
	for _, l := range lines[start+1 : end] {
		switch {
		case strings.HasPrefix(l, AutoStart):
			inside = true
		case inside && strings.HasPrefix(l, AutoEnd):
			inside = false
		case !inside:
			body = append(body, l)
		}
	}
	for len(body) > 0 && isBlank(body[len(body)-1]) {
		body = body[:len(body)-1]
	}
	out := append([]string{}, lines[:start+1]...)
	out = append(out, body...)
	if len(body) > 0 && len(blk) > 0 {
		out = append(out, "\n")
	}
	out = append(out, blk...)
	out = append(out, "\n", "\n")
	out = append(out, lines[end:]...)
	return strings.Join(out, ""), true
}

// FirstLine is the first non-empty line of the agent's own part of "## Next step" ("" when none).
func FirstLine(text string) string {
	in := false
	for _, l := range Lines(text) {
		switch {
		case nextHd.MatchString(l):
			in = true
		case head.MatchString(l):
			in = false
		case in && strings.HasPrefix(l, AutoStart):
			return ""
		case in && !isBlank(l):
			return strings.TrimRight(l, "\n")
		}
	}
	return ""
}
