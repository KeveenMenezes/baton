package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
)

// The cycle files of a task, in <task>/.task/. Each update reads the file under its lock, hands the value to fn and
// writes what fn returns over what was on disk (merge): unknown keys, and the order of the keys, survive.

// File names in <task>/.task/.
const (
	StateFile      = "state.json"
	AcceptanceFile = "acceptance.json"
	ReviewFile     = "review.json"
	MapFile        = "map.json"
	PRFile         = "pr.json"
)

// Path is a cycle file of the task folder dir.
func Path(dir, name string) string { return filepath.Join(dir, ".task", name) }

// freshState is what the bash state_read returns for a task without a state yet.
const freshState = `{"stage": null, "stage_log": [], "ready": null, "rounds": 0}`

// read returns the file's value, or fresh when it is missing or empty (bash: [[ -s $f ]]).
func read(path, fresh string) (*jv, error) {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(b) == 0 {
		b = []byte(fresh)
	}
	v, err := parse(b)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return v, nil
}

func decode[T any](path string, v *jv, out *T) error {
	if err := json.Unmarshal([]byte(v.compact()), out); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// ---- state.json

type transitionJSON struct {
	Stage *string `json:"stage"`
	From  *string `json:"from"`
	At    string  `json:"at"`
	TS    int64   `json:"ts"`
	By    string  `json:"by"`
}

type readyJSON struct {
	Next     *string `json:"next"`
	From     *string `json:"from"`
	At       string  `json:"at"`
	TS       int64   `json:"ts"`
	Note     string  `json:"note"`
	Kind     string  `json:"kind"`
	Check    string  `json:"check"`
	CheckWhy string  `json:"check_why"`
}

type stateJSON struct {
	Stage        *string          `json:"stage"`
	StageLog     []transitionJSON `json:"stage_log"`
	Ready        *readyJSON       `json:"ready"`
	Rounds       int              `json:"rounds"`
	PlanApproved bool             `json:"plan_approved"`
	CheckPhase   *string          `json:"check_phase"`
	EnvBlocked   []string         `json:"env_blocked"`
	Check        *string          `json:"check"`
	CheckWhy     *string          `json:"check_why"`
	Reviewing    string           `json:"reviewing"`
	Reviewed     string           `json:"reviewed"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func stateOf(path string, v *jv) (model.State, error) {
	var j stateJSON
	if err := decode(path, v, &j); err != nil {
		return model.State{}, err
	}
	st := model.State{Stage: model.Stage(str(j.Stage)), Rounds: j.Rounds, PlanApproved: j.PlanApproved,
		CheckPhase: str(j.CheckPhase), EnvBlocked: j.EnvBlocked, Check: str(j.Check), CheckWhy: j.CheckWhy,
		Reviewing: j.Reviewing, Reviewed: j.Reviewed}
	for _, t := range j.StageLog {
		st.StageLog = append(st.StageLog, model.Transition{Stage: model.Stage(str(t.Stage)), From: model.Stage(str(t.From)),
			Stamp: model.Stamp{At: t.At, TS: t.TS}, By: t.By})
	}
	if r := j.Ready; r != nil {
		st.Ready = &model.Ready{Next: model.Stage(str(r.Next)), From: model.Stage(str(r.From)), Stamp: model.Stamp{At: r.At, TS: r.TS},
			Note: r.Note, Kind: r.Kind, Check: r.Check, CheckWhy: r.CheckWhy}
	}
	return st, nil
}

// stateValue builds state.json in the key order of the bash filters (cmd_stage, cycle_set_ready, approve). Without
// stage the "stage" key is dropped: the note's front matter keeps it (ADR 0008).
func stateValue(st model.State, stage bool) *jv {
	o := object("stage")
	if stage {
		o.set("stage", jstrOrNull(string(st.Stage)))
	}
	log := &jv{kind: 'a'}
	for _, t := range st.StageLog {
		e := object().set("stage", jstrOrNull(string(t.Stage))).set("from", jstrOrNull(string(t.From)))
		e.opt("at", jstr(t.At)).opt("ts", jint(t.TS)).opt("by", jstr(t.By))
		log.vals = append(log.vals, e)
	}
	o.set("stage_log", log)
	if r := st.Ready; r != nil {
		rv := object("check", "check_why").set("next", jstrOrNull(string(r.Next))).set("from", jstrOrNull(string(r.From))).
			set("at", jstr(r.At)).set("ts", jint(r.TS)).set("note", jstr(r.Note)).set("kind", jstr(r.Kind))
		if r.Check != "" {
			rv.set("check", jstr(r.Check)).set("check_why", jstr(r.CheckWhy))
		}
		o.set("ready", rv)
	} else {
		o.set("ready", jnull)
	}
	env := st.EnvBlocked
	if env == nil {
		env = []string{}
	}
	o.opt("rounds", jint(int64(st.Rounds))).opt("plan_approved", jbool(st.PlanApproved)).
		opt("check_phase", jstrOrNull(st.CheckPhase)).opt("env_blocked", jstrs(env)).opt("check", jstrOrNull(st.Check))
	if st.CheckWhy != nil {
		o.opt("check_why", jstr(*st.CheckWhy))
	} else {
		o.opt("check_why", jnull)
	}
	o.opt("reviewing", jstr(st.Reviewing)).opt("reviewed", jstr(st.Reviewed))
	return o
}

// StageKeys are the keys a stage move writes even when zero (the bash cmd_stage filter sets them all).
var StageKeys = []string{"rounds", "plan_approved", "check_phase", "env_blocked"}

// State reads a task's state (the fresh state when it has none), with the stage of its note (ADR 0008: the front
// matter's "stage:", else, for an older note, state.json's, done when its status says done or closed). The values are
// as stored: cycle.NormalizeState turns the older names into the stages of today.
func (s *Store) State(dir string) (model.State, error) {
	p := Path(dir, StateFile)
	v, err := read(p, freshState)
	if err != nil {
		return model.State{}, err
	}
	st, err := stateOf(p, v)
	if err != nil {
		return st, err
	}
	if n := NoteIn(dir); n != "" {
		if txt, err := ReadNote(n); err == nil {
			st.Stage = model.Stage(memory.TaskStage(txt, string(st.Stage)))
		}
	}
	return st, nil
}

// NoteIn is the task note in its note folder dir: TASK.md (old layout) or <dir>/<name>.md (a vault); "" when none.
func NoteIn(dir string) string {
	for _, n := range []string{"TASK.md", filepath.Base(dir) + ".md"} {
		if p := filepath.Join(dir, n); isFile(p) {
			return p
		}
	}
	return ""
}

// HasState says whether the task has a non-empty state.json (the bash [[ -s … ]]).
func HasState(dir string) bool {
	fi, err := os.Stat(Path(dir, StateFile))
	return err == nil && fi.Size() > 0
}

// UpdateState runs fn on the task's state under its lock and saves what fn returns. fn returns, besides the new
// state, the keys it writes even when zero (StageKeys after a stage move, "check_why" after an approval).
func (s *Store) UpdateState(dir string, fn func(model.State) (model.State, []string, error)) (model.State, error) {
	p, unlock, err := s.lockCycle(dir, StateFile)
	if err != nil {
		return model.State{}, err
	}
	defer unlock()
	old, err := read(p, freshState)
	if err != nil {
		return model.State{}, err
	}
	st, err := stateOf(p, old)
	if err != nil {
		return model.State{}, err
	}
	// the stage's home: a note with a front matter (else state.json keeps it, as before). Its folder is the one of the
	// state file locked (<note folder>/.task/state.json), not dir: lockCycle follows a task migrated into the vault
	// while the lock was awaited, and dir's old note is gone by then.
	note := NoteIn(filepath.Dir(filepath.Dir(p)))
	if note != "" {
		txt, err := ReadNote(note)
		if err != nil {
			return st, err
		}
		if memory.HasFrontMatterBlock(txt) {
			st.Stage = model.Stage(memory.TaskStage(txt, string(st.Stage)))
		} else {
			note = ""
		}
	}
	nst, force, err := fn(st)
	if err != nil {
		return st, err
	}
	fk := map[string]bool{}
	for _, k := range force {
		fk[k] = true
	}
	if note != "" {
		// the note first: it is the stage's only home; state.json then drops its copy. The note's stage was read
		// without the note's lock, and other writers set it under that lock only (task close, mark_done_if_finished
		// in the bash): so it is written only when fn moved it, or an older note gets its stage: key for the first
		// time; a transition that kept it (task ready, an approval) leaves the note's as it is now.
		stage := string(cycle.Normalize(string(nst.Stage)))
		moved := stage != string(cycle.Normalize(string(st.Stage)))
		if err := s.editField(note, func(t string) string {
			if !moved && memory.HasFrontMatter(t, "stage") {
				return t
			}
			return memory.SetTaskStage(t, stage)
		}); err != nil {
			return st, err
		}
	}
	return nst, writeAtomic(p, merge(old, stateValue(nst, note == ""), fk).indent(), ".state.")
}

// ---- acceptance.json and review.json

func criterionValue(c model.Criterion) *jv {
	steps := c.Steps
	if steps == nil {
		steps = []string{}
	}
	o := object("at", "note").set("id", jstr(c.ID)).set("description", jstr(c.Description)).set("steps", jstrs(steps)).
		set("passes", jbool(c.Passes))
	if c.At != "" {
		o.set("at", jstr(c.At))
	}
	if c.Note != "" {
		o.set("note", jstr(c.Note))
	}
	return o
}

func findingValue(f model.Finding) *jv {
	line := jnull
	if f.Line > 0 {
		line = jint(int64(f.Line))
	}
	return object().set("id", jstr(f.ID)).set("severity", jstr(f.Severity)).set("file", jstr(f.File)).set("line", line).
		set("summary", jstr(f.Summary)).set("status", jstr(f.Status)).opt("sha", jstr(f.SHA))
}

func list[T any](items []T, f func(T) *jv) *jv {
	a := &jv{kind: 'a'}
	for _, x := range items {
		a.vals = append(a.vals, f(x))
	}
	return a
}

// Acceptance reads a task's criteria (none when the file is missing or empty).
func (s *Store) Acceptance(dir string) ([]model.Criterion, error) {
	var out []model.Criterion
	p := Path(dir, AcceptanceFile)
	v, err := read(p, "[]")
	if err == nil {
		err = decode(p, v, &out)
	}
	return out, err
}

// UpdateAcceptance runs fn on the criteria under the file's lock and saves what it returns.
func (s *Store) UpdateAcceptance(dir string, fn func([]model.Criterion) ([]model.Criterion, error)) ([]model.Criterion, error) {
	return update(s, dir, AcceptanceFile, ".acceptance.", fn, criterionValue)
}

// Review reads a task's findings.
func (s *Store) Review(dir string) ([]model.Finding, error) {
	var out []model.Finding
	p := Path(dir, ReviewFile)
	v, err := read(p, "[]")
	if err == nil {
		err = decode(p, v, &out)
	}
	return out, err
}

// UpdateReview runs fn on the findings under the file's lock and saves what it returns.
func (s *Store) UpdateReview(dir string, fn func([]model.Finding) ([]model.Finding, error)) ([]model.Finding, error) {
	return update(s, dir, ReviewFile, ".review.", fn, findingValue)
}

func update[T any](s *Store, dir, name, prefix string, fn func([]T) ([]T, error), enc func(T) *jv) ([]T, error) {
	p, unlock, err := s.lockCycle(dir, name)
	if err != nil {
		return nil, err
	}
	defer unlock()
	old, err := read(p, "[]")
	if err != nil {
		return nil, err
	}
	var cur []T
	if err := decode(p, old, &cur); err != nil {
		return nil, err
	}
	nw, err := fn(cur)
	if err != nil {
		return cur, err
	}
	return nw, writeAtomic(p, merge(old, list(nw, enc), nil).indent(), prefix)
}

// ---- map.json

func mapValue(m cycle.Map) *jv {
	o := object()
	o.set("nodes", list(m.Nodes, func(n cycle.Node) *jv {
		return object().opt("id", jstr(n.ID)).opt("kind", jstr(n.Kind)).opt("label", jstr(n.Label)).opt("summary", jstr(n.Summary)).
			set("status", jstr(n.Status)).opt("link", jstr(n.Link))
	}))
	o.set("edges", list(m.Edges, func(e cycle.Edge) *jv { return object().set("from", jstr(e.From)).set("to", jstr(e.To)) }))
	return o
}

// Map reads a task's change map (an empty one when it has none). Node statuses are as stored.
func (s *Store) Map(dir string) (cycle.Map, error) {
	_, m, err := readMap(Path(dir, MapFile))
	return m, err
}

func readMap(p string) (*jv, cycle.Map, error) {
	var m cycle.Map
	if !exists(p) {
		return nil, m, nil
	}
	v, err := read(p, `{"nodes": [], "edges": []}`)
	if err == nil {
		err = decode(p, v, &m)
	}
	return v, m, err
}

// MapJSON is the map as map.py's "show" prints it: compact, each node with its shown status.
func MapJSON(m cycle.Map) string {
	o := mapValue(m)
	eff := m.Effective()
	for i, n := range o.get("nodes").vals {
		n.set("shown", jstr(eff[m.Nodes[i].ID]))
	}
	return o.compact()
}

// OrderJSON is map.py's "order --json": the nodes in order, each with its shown status.
func OrderJSON(m cycle.Map) string {
	eff := m.Effective()
	a := &jv{kind: 'a'}
	for _, n := range m.Order() {
		a.vals = append(a.vals, object().set("id", jstr(n.ID)).set("kind", jstr(n.Kind)).set("label", jstr(n.Label)).
			set("summary", jstr(n.Summary)).set("status", jstr(n.Status)).set("link", jstr(n.Link)).set("shown", jstr(eff[n.ID])))
	}
	return a.compact()
}

// UpdateMap runs fn on the change map under its lock and saves what it returns (with every node's status, as
// map.py's load sets it). fn returning false saves nothing.
func (s *Store) UpdateMap(dir string, fn func(cycle.Map) (cycle.Map, bool, error)) (cycle.Map, error) {
	p, unlock, err := s.lockCycle(dir, MapFile)
	if err != nil {
		return cycle.Map{}, err
	}
	defer unlock()
	old, m, err := readMap(p)
	if err != nil {
		return m, err
	}
	nm, save, err := fn(m)
	if err != nil || !save {
		return nm, err
	}
	return nm, writeAtomic(p, merge(old, mapValue(nm), nil).indent(), ".map.")
}

// ---- pr.json (written by the bash pr_sync; read only)

// PRs reads a task's pull requests.
func (s *Store) PRs(dir string) (model.PRs, error) {
	var out model.PRs
	p := Path(dir, PRFile)
	v, err := read(p, "{}")
	if err == nil {
		err = decode(p, v, &out)
	}
	return out, err
}
