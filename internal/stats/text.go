package stats

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (s Session) obj() obj {
	avg := int64(0)
	if s.Calls > 0 {
		avg = s.CtxSum / s.Calls
	}
	tc := s.TaskCalls
	if tc == nil {
		tc = obj{}
	}
	return obj{{"session", s.ID}, {"account", s.Account}, {"where", s.Where}, {"id", s.Place}, {"role", s.Role},
		{"calls", s.Calls}, {"avg_ctx", avg}, {"peak_ctx", s.Peak}, {"compactions", s.Compactions},
		{"ctx_total", s.CtxSum}, {"subagent_ctx", s.SubagentCtx}, {"cwd", s.Cwd}, {"active_s", s.ActiveS},
		{"task_calls", tc}}
}

// JSON is json.dump({"summary": …, "sessions": […]}, indent=1), without the final newline.
func (r Report) JSON() string {
	ss := make([]any, len(r.Sessions))
	for i, s := range r.Sessions {
		ss[i] = s.obj()
	}
	return dump(obj{{"summary", r.Summary}, {"sessions", ss}})
}

func (r Report) field(k string) any {
	for _, e := range r.Summary {
		if e.k == k {
			return e.v
		}
	}
	return nil
}

// pad is an f-string field of width w (strings to the left, as Python): padded, never cut.
func pad(s string, w int) string {
	if n := utf8.RuneCountInString(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func rpad(s string, w int) string {
	if n := utf8.RuneCountInString(s); n < w {
		return strings.Repeat(" ", w-n) + s
	}
	return s
}

// head and tail are s[:n] and s[-n:] by characters.
func head(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case pyFloat:
		return float64(x)
	}
	return 0
}

// pct is format(x, ".Nf%").
func pct(v any, n int) string { return strconv.FormatFloat(asFloat(v)*100, 'f', n, 64) + "%" }

func check(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}

// Text is stats.py's table and checks.
func (r Report) Text() string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("%s %s %s %s %s %s %s %s %s\n", pad("session", 9), pad("where", 5), pad("id", 30), pad("role", 11),
		rpad("calls", 5), rpad("avg ctx", 8), rpad("peak", 6), rpad("comp", 4), rpad("subag", 6))
	for i, s := range r.Sessions {
		if i == 25 {
			break
		}
		role := s.Role
		if role == "" {
			role = "-"
		}
		avg := s.CtxSum / max(s.Calls, 1)
		p("%s %s %s %s %5d %7.0fk %5.0fk %4d %5.1fM\n", pad(head(s.ID, 8), 9), pad(s.Where, 5), pad(tail(s.Place, 30), 30),
			pad(role, 11), s.Calls, float64(avg)/1e3, float64(s.Peak)/1e3, s.Compactions, float64(s.SubagentCtx)/1e6)
	}
	days := strconv.FormatFloat(asFloat(r.days), 'g', 6, 64)
	avgCtx := asFloat(r.field("avg_ctx_per_call"))
	over := r.field("sessions_over_3_compactions").(int64)
	share := r.field("in_task_share")
	p("\n")
	p("sessions: %d in %s days\n", r.field("sessions"), days)
	p("%s average context per call: %.0fk (target < %dk)\n", check(avgCtx < targetAvgCtx), avgCtx/1e3, targetAvgCtx/1000)
	p("%s sessions with more than %d compactions: %d (max %d)\n", check(over == 0), targetCompact, over, r.field("max_compactions"))
	p("%s context tokens in a task or epic folder: %s (target ≥ %s)\n", check(asFloat(share) >= targetInTask), pct(share, 0), pct(pyFloat(targetInTask), 0))
	if c := r.field("controller_avg_ctx"); c != nil {
		cf := asFloat(c)
		p("%s controller average context: %.0fk (target < %dk)\n", check(cf < targetController), cf/1e3, targetController/1000)
	}
	p("  subagents' share of context tokens: %s\n", pct(r.field("subagent_share"), 1))
	p("  active tasks with a Next step: %s\n", r.field("active_tasks_with_next_step"))
	c := r.field("cycle").(obj)
	var hours []string
	for _, e := range c[1].v.(obj) {
		hours = append(hours, e.k+" "+str(e.v))
	}
	hs := strings.Join(hours, " ")
	if hs == "" {
		hs = "none"
	}
	p("  task cycle: %d tasks with a stage · hours per stage: %s · average rounds %s\n", c[0].v, hs, str(c[2].v))
	p("  tooling hours (dotfiles, the Ambiente epic): %s\n", str(r.field("tooling_hours")))
	tc := r.field("task_calls").(obj)
	line := fmt.Sprintf("  task calls by the agents: %d (%s per task session)", tc[0].v, str(tc[1].v))
	if len(r.calls) > 0 {
		line += " · " + joinCounts(r.calls, 12)
	}
	p("%s\n", line)
	for _, e := range r.byRole {
		p("    %s %s\n", pad(e.k, 11), joinCounts(e.v.(obj), 8))
	}
	if len(r.tasks) > 0 {
		p("\n%s %s %s %s %s %s %s %s %s\n", pad("task", 34), pad("stage", 6), rpad("lead h", 6), rpad("gates", 5),
			rpad("user", 4), rpad("tokens", 7), rpad("finds", 5), rpad("rounds", 6), rpad("skip", 4))
		rows := append([]taskRow{}, r.tasks...)
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].task.(string) < rows[j].task.(string) })
		for _, x := range rows {
			lt := "-"
			if x.leadTime != nil {
				lt = str(x.leadTime)
			}
			stage := "-"
			if truthyAny(x.stage) {
				stage = str(x.stage)
			}
			p("%s %s %s %5d %4d %6.1fM %5d %s %4d\n", pad(head(x.task.(string), 34), 34), pad(stage, 6), rpad(lt, 6),
				x.gates, x.interventions, float64(x.tokens)/1e6, x.findings, rpad(str(x.rounds), 6), x.skipped)
		}
	}
	return b.String()
}

func truthyAny(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case pyNum:
		f, _ := jsonNumber(x).Float64()
		return f != 0
	}
	return true
}

func joinCounts(o obj, n int) string {
	var parts []string
	for i, e := range o {
		if i == n {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d", e.k, e.v))
	}
	return strings.Join(parts, " ")
}
