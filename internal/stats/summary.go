package stats

import (
	"math"
	"path/filepath"
	"sort"
	"strings"
)

// The task cycle: older stage names count as their new stage; exits are left out of the hours.
var (
	normStage = map[string]string{"plan": "build", "dev": "build", "docs": "build", "review": "check", "test": "check", "pr": "ship"}
	exits     = map[string]bool{"done": true, "discarded": true, "paused": true, "descartada": true, "pausada": true}
)

type taskRow struct {
	task, stage                                       any // stage: a string or nil
	rounds                                            any
	leadTime                                          any // pyFloat or nil
	gates, interventions, findings, blocking, skipped int
	tokens                                            int64
}

func (t taskRow) obj() obj {
	return obj{{"task", t.task}, {"stage", t.stage}, {"rounds", t.rounds}, {"lead_time_h", t.leadTime},
		{"user_gates", t.gates}, {"user_interventions", t.interventions}, {"tokens", t.tokens},
		{"findings", t.findings}, {"findings_blocking", t.blocking}, {"checks_skipped", t.skipped}}
}

// val turns a value decoded with UseNumber into what Python prints.
func val(v any) any {
	switch x := v.(type) {
	case nil, string, bool:
		return x
	case jsonNumber:
		return pyNum(x)
	}
	return v
}

func stageName(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	if n, ok := normStage[s]; ok {
		return n, true
	}
	return s, true
}

// norm is norm.get(x, x) on a value of the state file.
func norm(v any) any {
	if s, ok := stageName(v); ok {
		return s
	}
	return val(v)
}

// fnum is a JSON number as Python arithmetic sees it; ok false for None or a non-number.
func fnum(v any) (float64, bool) {
	n, ok := v.(jsonNumber)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

func truthyV(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case jsonNumber:
		f, _ := x.Float64()
		return f != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func get(m map[string]any, k string, def any) any {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

// cycle reads the task cycle of every task with a stage: hours per stage, rounds and one row per task.
func cycleOf(o Options, now float64, tokensByTask map[string]int64) (int, obj, []any, []taskRow) {
	cycTasks := 0
	perStage := obj{}
	idx := map[string]int{}
	var rounds []any
	var rows []taskRow
	for i, root := range o.Roots {
		for _, t := range tasksIn(root, o.vaultOf(i)) {
			tdir := t.noteDir
			if isLink(t.dir) || !exists(filepath.Join(tdir, ".task", "state.json")) {
				continue
			}
			var st map[string]any
			if decodeFile(filepath.Join(tdir, ".task", "state.json"), &st) != nil || st == nil {
				continue
			}
			logv, _ := st["stage_log"].([]any)
			var log []map[string]any
			has := false
			for _, e := range logv {
				m, _ := e.(map[string]any)
				if m == nil {
					m = map[string]any{}
				}
				log = append(log, m)
				has = has || truthyV(m["stage"])
			}
			if !has {
				continue
			}
			tid := t.id
			cycTasks++
			r := get(st, "rounds", jsonNumber("0"))
			rounds = append(rounds, r)
			var firstBuild, firstShip any
			buildSet := false
			user, skipped, shipByUser := 0, 0, 0
			for i, e := range log {
				stg, frm := norm(e["stage"]), norm(e["from"])
				by := get(e, "by", "user")
				if by == "user" {
					user++
				}
				if stg == "build" && !buildSet && e["ts"] != nil {
					firstBuild, buildSet = e["ts"], true
				}
				if stg == "ship" {
					if !truthyV(firstShip) {
						firstShip = e["ts"]
					}
					if frm != "check" {
						skipped++
					}
					if by == "user" {
						shipByUser++
					}
				}
				s, _ := stg.(string)
				if s == "" || exits[s] || !truthyV(e["ts"]) {
					continue
				}
				ts, _ := fnum(e["ts"])
				end := now
				if i+1 < len(log) {
					end, _ = fnum(log[i+1]["ts"]) // None → 0: (end or ts)
				}
				if end == 0 {
					end = ts
				}
				if _, ok := idx[s]; !ok {
					idx[s] = len(perStage)
					perStage = append(perStage, kv{s, float64(0)})
				}
				perStage[idx[s]].v = perStage[idx[s]].v.(float64) + math.Max(end-ts, 0)
			}
			text, err := readText(t.md)
			approvals := 0
			if err == nil {
				approvals = strings.Count(text, "plan approved by the user")
			}
			var findings []any
			if decodeFile(filepath.Join(tdir, ".task", "review.json"), &findings) != nil {
				findings = nil
			}
			blocking := 0
			for _, f := range findings {
				if m, ok := f.(map[string]any); ok && m["severity"] == "blocking" {
					blocking++
				}
			}
			stage := st["stage"]
			if s, ok := frontMatter(t.md)["stage"]; ok { // the note's (ADR 0008)
				stage = s
				if s == "" {
					stage = nil
				}
			}
			row := taskRow{task: tid, stage: norm(stage), rounds: val(r), gates: approvals + shipByUser,
				interventions: user + approvals, tokens: tokensByTask[tid], findings: len(findings), blocking: blocking,
				skipped: skipped}
			fb, okb := fnum(firstBuild)
			fs, oks := fnum(firstShip)
			if okb && oks && fb != 0 && fs != 0 {
				row.leadTime = pyFloat(round((fs-fb)/3600, 1))
			}
			rows = append(rows, row)
		}
	}
	for i := range perStage {
		perStage[i].v = pyFloat(round(perStage[i].v.(float64)/3600, 1))
	}
	return cycTasks, perStage, rounds, rows
}

// Collect is stats.py's main without the printing.
func Collect(o Options) Report {
	now := float64(o.Now.UnixNano()) / 1e9
	cutoff := now - o.Days*86400
	bySession, byDir := indexRoles(o)
	ss, subCtx := sessions(o, cutoff, bySession, byDir)

	var total, calls int64
	for _, s := range ss {
		total += s.CtxSum
		calls += s.Calls
	}
	if total == 0 {
		total = 1
	}
	if calls == 0 {
		calls = 1
	}
	var inTask, ctlCtx, ctlCalls, maxComp, over int64
	ctl := false
	tokensByTask := map[string]int64{}
	inTaskSessions, inTaskCalls := 0, 0
	var toolingS int64
	for _, s := range ss {
		if s.Where == "task" || s.Where == "epic" {
			inTask += s.CtxSum
		}
		if s.Role == "controller" {
			ctl = true
			ctlCtx += s.CtxSum
			ctlCalls += s.Calls
		}
		maxComp = max(maxComp, s.Compactions)
		if s.Compactions > targetCompact {
			over++
		}
		if s.Where == "task" {
			tokensByTask[s.Place] += s.CtxSum
			inTaskSessions++
			for _, e := range s.TaskCalls {
				inTaskCalls += e.v.(int)
			}
		}
		if strings.Contains(s.Cwd, "/dotfiles") || (s.Where == "epic" && strings.HasPrefix(s.Place, "gh-dotfiles")) ||
			(s.Where == "task" && strings.HasPrefix(s.Place, "dotfiles-")) {
			toolingS += s.ActiveS
		}
	}

	var withNext, active int
	for i, root := range o.Roots {
		for _, t := range tasksIn(root, o.vaultOf(i)) {
			md := t.md
			if !fmStatus[taskStatus(frontMatter(md))] {
				continue
			}
			text, _ := readText(md)
			active++
			if strings.TrimFunc(nextStepOwn(text), isPySpace) != "" {
				withNext++
			}
		}
	}

	cycTasks, perStage, rounds, rows := cycleOf(o, now, tokensByTask)
	var avgRounds any = 0
	if len(rounds) > 0 {
		var sum float64
		for _, r := range rounds {
			f, _ := fnum(r)
			sum += f
		}
		avgRounds = pyFloat(round(sum/float64(len(rounds)), 2))
	}

	bySub := obj{}
	subIdx := map[string]int{}
	roleIdx := map[string]int{}
	var byRole []kv
	totalCalls := 0
	for _, s := range ss {
		r := s.Role
		if r == "" {
			r = "other"
		}
		for _, e := range s.TaskCalls {
			n := e.v.(int)
			totalCalls += n
			if _, ok := subIdx[e.k]; !ok {
				subIdx[e.k] = len(bySub)
				bySub = append(bySub, kv{e.k, 0})
			}
			bySub[subIdx[e.k]].v = bySub[subIdx[e.k]].v.(int) + n
			if _, ok := roleIdx[r]; !ok {
				roleIdx[r] = len(byRole)
				byRole = append(byRole, kv{r, obj{}})
			}
			ro := byRole[roleIdx[r]].v.(obj)
			found := false
			for i := range ro {
				if ro[i].k == e.k {
					ro[i].v = ro[i].v.(int) + n
					found = true
				}
			}
			if !found {
				ro = append(ro, kv{e.k, n})
			}
			byRole[roleIdx[r]].v = ro
		}
	}
	byCount := func(o obj) obj {
		o = append(obj{}, o...)
		sort.SliceStable(o, func(i, j int) bool { return o[i].v.(int) > o[j].v.(int) })
		return o
	}
	sort.SliceStable(byRole, func(i, j int) bool { return byRole[i].k < byRole[j].k })
	roles := obj{}
	for _, r := range byRole {
		roles = append(roles, kv{r.k, byCount(r.v.(obj))})
	}
	perTaskSession := pyFloat(round(float64(inTaskCalls)/float64(max(inTaskSessions, 1)), 1))

	var days any = int(o.Days)
	if o.DaysGiven || o.Days != math.Trunc(o.Days) {
		days = pyFloat(o.Days)
	}
	var share any = 0
	if len(ss) > 0 {
		share = pyFloat(round(float64(inTask)/float64(total), 2))
	}
	var ctlAvg any
	if ctl {
		ctlAvg = ctlCtx / max(ctlCalls, 1)
	}
	tasks := make([]any, len(rows))
	for i, r := range rows {
		tasks[i] = r.obj()
	}
	sub := byCount(bySub)
	rep := Report{Sessions: ss, days: days, tasks: rows, calls: sub, byRole: roles}
	rep.Summary = obj{
		{"date", o.Now.Format("2006-01-02")}, {"days", days}, {"sessions", len(ss)},
		{"avg_ctx_per_call", sumCtx(ss) / calls},
		{"max_compactions", maxComp},
		{"sessions_over_3_compactions", over},
		{"in_task_share", share},
		{"subagent_share", pyFloat(round(float64(subCtx)/float64(total+subCtx), 3))},
		{"controller_avg_ctx", ctlAvg},
		{"active_tasks_with_next_step", itoa(withNext) + "/" + itoa(active)},
		{"cycle", obj{{"tasks_with_a_stage", cycTasks}, {"hours_per_stage", perStage}, {"avg_rounds", avgRounds}}},
		{"tasks", tasks},
		{"task_calls", obj{{"total", totalCalls}, {"per_task_session", perTaskSession}, {"by_subcommand", sub}, {"by_role", roles}}},
		{"tooling_hours", pyFloat(round(float64(toolingS)/3600, 1))},
		{"targets", Targets},
	}
	return rep
}

func sumCtx(ss []Session) int64 {
	var n int64
	for _, s := range ss {
		n += s.CtxSum
	}
	return n
}
