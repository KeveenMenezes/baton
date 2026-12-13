package cycle

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Change is one stage change with the time spent in the stage it entered.
type Change struct {
	At, From, Stage, By string
	Seconds             int64
}

// Total is the time spent in one stage, over every visit.
type Total struct {
	Stage   string
	Seconds int64
}

// History is the stage history with the time per stage (stages in the order first entered).
// Ported from loop.py history (dotfiles task).
func History(st model.State, now int64) (changes []Change, totals []Total) {
	idx := map[string]int{}
	for i, e := range st.StageLog {
		start, end := e.TS, now
		if i+1 < len(st.StageLog) {
			end = st.StageLog[i+1].TS
		}
		var dur int64
		if start != 0 && end != 0 {
			dur = max(end-start, 0)
		}
		s := string(e.Stage)
		if s == "" {
			s = "not set"
		}
		if j, ok := idx[s]; ok {
			totals[j].Seconds += dur
		} else {
			idx[s] = len(totals)
			totals = append(totals, Total{s, dur})
		}
		changes = append(changes, Change{At: e.At, From: string(e.From), Stage: s, By: e.By, Seconds: dur})
	}
	return changes, totals
}

// Human is a duration as loop.py prints it: 3d4h, 2h05m, 12m.
func Human(s int64) string {
	switch {
	case s >= 86400:
		return fmt.Sprintf("%dd%dh", s/86400, s%86400/3600)
	case s >= 3600:
		return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%dm", s/60)
}

func pad(s string, w int, right bool) string {
	n := utf8.RuneCountInString(s)
	if n >= w {
		return s
	}
	if right {
		return strings.Repeat(" ", w-n) + s
	}
	return s + strings.Repeat(" ", w-n)
}

// HistoryText is `cycle <id> --history`: one line per change, then the time per stage and the rounds.
func HistoryText(st model.State, now int64) string {
	changes, totals := History(st, now)
	var b strings.Builder
	for _, c := range changes {
		at := c.At
		if r := []rune(at); len(r) > 16 {
			at = string(r[:16])
		}
		from := c.From
		if from == "" {
			from = "·"
		}
		fmt.Fprintf(&b, "%s  %s → %s %s %s\n", pad(strings.Replace(at, "T", " ", 1), 16, false), pad(from, 9, true),
			pad(c.Stage, 10, false), pad(c.By, 10, false), pad(Human(c.Seconds), 7, true))
	}
	var t []string
	for _, x := range totals {
		t = append(t, x.Stage+" "+Human(x.Seconds))
	}
	per := strings.Join(t, "  ")
	if per == "" {
		per = "none"
	}
	fmt.Fprintf(&b, "\ntime per stage: %s   rounds: %d\n", per, st.Rounds)
	return b.String()
}

// HistoryJSON is `cycle <id> --history --json`, as Python's json.dumps writes it (", " and ": ", non-ASCII
// escaped).
func HistoryJSON(st model.State, now int64) string {
	changes, totals := History(st, now)
	var b strings.Builder
	b.WriteString(`{"changes": [`)
	for i, c := range changes {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, `{"at": %s, "from": %s, "stage": %s, "by": %s, "seconds": %d}`, pyStr(c.At), pyStr(c.From),
			pyStr(c.Stage), pyStr(c.By), c.Seconds)
	}
	b.WriteString(`], "totals": {`)
	for i, t := range totals {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s: %d", pyStr(t.Stage), t.Seconds)
	}
	fmt.Fprintf(&b, `}, "rounds": %d}`, st.Rounds)
	return b.String()
}

// pyStr is a JSON string with Python's ensure_ascii escapes.
func pyStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r > 0x7f:
			if r > 0xffff {
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
