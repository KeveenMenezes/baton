package stats

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Usage is what one transcript holds inside the window. Ported from usage_of (dotfiles task/stats.py).
type Usage struct {
	Calls, CtxSum, Peak, Compactions int64
	Cwd                              string
	ActiveS                          int64
	TaskCalls                        obj // subcommand → count, in first-seen order
}

type line struct {
	Cwd       json.RawMessage `json:"cwd"`
	Timestamp json.RawMessage `json:"timestamp"`
	Compact   json.RawMessage `json:"isCompactSummary"`
	Subtype   json.RawMessage `json:"subtype"`
	Message   json.RawMessage `json:"message"`
}

type message struct {
	Content json.RawMessage `json:"content"`
	Usage   json.RawMessage `json:"usage"`
}

type block struct {
	Type  json.RawMessage `json:"type"`
	Name  json.RawMessage `json:"name"`
	ID    json.RawMessage `json:"id"`
	Input json.RawMessage `json:"input"`
}

// asString is isinstance(v, str).
func asString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(raw, &s) == nil
}

func isObject(raw json.RawMessage) bool { return len(raw) > 0 && raw[0] == '{' }

// truthy is Python's bool() of a JSON value.
func truthy(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	switch {
	case s == "" || s == "null" || s == "false" || s == `""` || s == "[]" || s == "{}":
		return false
	case s[0] == '[' || s[0] == '{':
		var v any
		_ = json.Unmarshal(raw, &v)
		switch x := v.(type) {
		case []any:
			return len(x) > 0
		case map[string]any:
			return len(x) > 0
		}
	case s[0] == '-' || (s[0] >= '0' && s[0] <= '9'):
		var f float64
		_ = json.Unmarshal(raw, &f)
		return f != 0
	}
	return true
}

// tsOf is ts_of: the line's timestamp in seconds, as datetime.fromisoformat(...).timestamp().
func tsOf(raw json.RawMessage) (float64, bool) {
	s, ok := asString(raw)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(s, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999-07:00", "2006-01-02T15:04:05-07:00",
		"2006-01-02 15:04:05.999999999-07:00", "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return float64(t.UnixMicro()) / 1e6, true
		}
	}
	return 0, false
}

func num(raw json.RawMessage) int64 {
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return 0
	}
	if i, err := n.Int64(); err == nil {
		return i
	}
	f, _ := n.Float64()
	return int64(f)
}

// ReadUsage counts only the calls (and compactions) whose own timestamp is inside the window (at or after
// cutoff, in Unix seconds): a long-lived transcript touched today no longer brings its whole history in.
// ActiveS = time between calls, gaps over 15 minutes left out.
func ReadUsage(r io.Reader, cutoff float64) Usage {
	var u Usage
	cwdSet := false
	var stamps []float64
	seenTools := map[string]bool{}
	counts := map[string]int{}
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) > 0 {
			u.line(raw, cutoff, &cwdSet, &stamps, seenTools, counts)
		}
		if err != nil {
			break
		}
	}
	sort.Float64s(stamps)
	var active float64
	for i := 1; i < len(stamps); i++ {
		if d := stamps[i] - stamps[i-1]; d <= 900 {
			active += d
		}
	}
	u.ActiveS = int64(active)
	for i := range u.TaskCalls {
		u.TaskCalls[i].v = counts[u.TaskCalls[i].k]
	}
	return u
}

func (u *Usage) line(raw []byte, cutoff float64, cwdSet *bool, stamps *[]float64, seenTools map[string]bool, counts map[string]int) {
	if !utf8.Valid(raw) {
		raw = []byte(strings.ToValidUTF8(string(raw), "")) // open(..., errors="ignore")
	}
	var d line
	if len(bytes.TrimSpace(raw)) == 0 || raw[firstNonSpace(raw)] != '{' || json.Unmarshal(raw, &d) != nil {
		return
	}
	if !*cwdSet {
		if s, ok := asString(d.Cwd); ok {
			u.Cwd, *cwdSet = s, true
		}
	}
	t, hasT := tsOf(d.Timestamp)
	if hasT && t < cutoff {
		return
	}
	if sub, _ := asString(d.Subtype); truthy(d.Compact) || sub == "compact_boundary" {
		u.Compactions++
	}
	if !isObject(d.Message) {
		return
	}
	var m message
	if json.Unmarshal(d.Message, &m) != nil {
		return
	}
	if len(m.Content) > 0 && m.Content[0] == '[' && bytes.Contains(m.Content, []byte(`"tool_use"`)) {
		var blocks []json.RawMessage
		_ = json.Unmarshal(m.Content, &blocks)
		for _, braw := range blocks {
			var c block
			if !isObject(braw) || json.Unmarshal(braw, &c) != nil {
				continue
			}
			typ, _ := asString(c.Type)
			name, _ := asString(c.Name)
			id := string(c.ID)
			if id == "" {
				id = "null"
			}
			if typ != "tool_use" || name != "Bash" || seenTools[id] {
				continue
			}
			seenTools[id] = true
			var cmd string
			if isObject(c.Input) {
				var in struct {
					Command json.RawMessage `json:"command"`
				}
				_ = json.Unmarshal(c.Input, &in)
				cmd, _ = asString(in.Command)
			}
			for _, k := range TaskCalls(cmd) {
				if counts[k] == 0 {
					u.TaskCalls = append(u.TaskCalls, kv{k, 0})
				}
				counts[k]++
			}
		}
	}
	if isObject(m.Usage) {
		var us map[string]json.RawMessage
		_ = json.Unmarshal(m.Usage, &us)
		c := num(us["input_tokens"]) + num(us["cache_read_input_tokens"]) + num(us["cache_creation_input_tokens"])
		u.Calls++
		u.CtxSum += c
		u.Peak = max(u.Peak, c)
		if hasT {
			*stamps = append(*stamps, t)
		}
	}
}

func firstNonSpace(b []byte) int {
	for i, c := range b {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return i
		}
	}
	return 0
}

// ws and nws are Python's \s and \S on str patterns (Unicode whitespace), which RE2's ASCII \s is not.
const ws = `[\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}]`
const nws = `[^\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}]`

var (
	taskCall = regexp.MustCompile(`(?:^` + ws + `*|[;&|(` + "`" + `\n]` + ws + `*|/bin/|\b[A-Z_][A-Z0-9_]*=` + nws + `*` + ws + `+)task` +
		ws + `+([a-z][a-z-]*)((?:` + ws + `+[^\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z};&|)` + "`" + `]+){0,2})`)
	verb = regexp.MustCompile(`^[a-z][a-z-]*$`)
	// task accept <id|.> list → "accept list"; task epic sync → "epic sync"
	verbAfterID = map[string]bool{"accept": true, "review-finding": true, "map": true, "pr": true}
	verbFirst   = map[string]bool{"epic": true}
)

// TaskCalls is the `task` subcommands one Bash command line runs: ["log", "accept list", …].
// Ported from task_calls (dotfiles task/stats.py).
func TaskCalls(command string) []string {
	var out []string
	for _, m := range taskCall.FindAllStringSubmatch(command, -1) {
		sub, rest := m[1], strings.FieldsFunc(m[2], isPySpace)
		v := ""
		if verbAfterID[sub] && len(rest) >= 2 {
			v = rest[1]
		} else if verbFirst[sub] && len(rest) > 0 {
			v = rest[0]
		}
		if v != "" && verb.MatchString(v) {
			out = append(out, sub+" "+v)
		} else {
			out = append(out, sub)
		}
	}
	return out
}

// isPySpace is str.isspace() for one character.
func isPySpace(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == ' ':
		return true
	case r >= 0x1c && r <= 0x1f, r == 0x85, r == 0xa0, r == 0x1680, r >= 0x2000 && r <= 0x200a,
		r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000:
		return true
	}
	return false
}
