package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/shellcmd"
	"github.com/KeveenMenezes/baton/internal/store"
)

// staleAgent: an entry not updated for this long is a session that ended without its SessionEnd hook.
const staleAgent = 7 * 24 * time.Hour

const hookUsage = "hook session-start|post-tool|stop|agent-state"

func init() {
	register(Command{Name: "hook", Usage: hookUsage,
		Summary: "Claude Code hooks (the event on stdin): session-start gives the agent its note, epic and cycle; " +
			"post-tool logs pushes, PRs and green tests and keeps the note in shape; stop reminds once per stage; " +
			"agent-state records the agent's status (tmux, none)",
		Run: runHook})
}

// runHook runs a Claude Code hook. A hook never fails the agent's session: a problem goes to stderr (which Claude
// Code ignores when the hook exits 0) and the command exits 0.
func runHook(args []string, out, errw io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: %s %s", prog(), hookUsage)
	}
	switch args[0] {
	case "agent-state":
		return hookAgentState(errw)
	case "session-start", "post-tool", "stop":
	default:
		return fmt.Errorf("usage: %s %s", prog(), hookUsage)
	}
	in := readHookInput()
	var buf bytes.Buffer // the whole answer or none: a hook that fails half-way says nothing
	err := map[string]func(*hookEnv, *bytes.Buffer) error{
		"session-start": hookSessionStart, "post-tool": hookPostTool, "stop": hookStop,
	}[args[0]](newHookEnv(in, errw), &buf)
	if err != nil {
		fmt.Fprintf(errw, "%s hook %s: %v\n", prog(), args[0], err)
		return nil
	}
	_, _ = out.Write(buf.Bytes())
	return nil
}

func hookAgentState(errw io.Writer) error {
	var ev agentstate.Event
	if err := json.NewDecoder(io.LimitReader(host.Stdin, 1<<20)).Decode(&ev); err != nil {
		fmt.Fprintf(errw, "baton hook agent-state: %v\n", err)
		return nil
	}
	r := agentstate.Registry{Dir: agentstate.Dir(host.Getenv), Now: host.Now}
	if err := r.Apply(ev, agentstate.WhereFrom(host.Getenv)); err != nil {
		fmt.Fprintf(errw, "baton hook agent-state: %v\n", err)
	}
	if ev.Name == "SessionStart" {
		r.Prune(staleAgent)
	}
	return nil
}

// hookInput is what Claude Code sends a hook on stdin (the fields these hooks read).
type hookInput struct {
	Cwd            string          `json:"cwd"`
	Session        string          `json:"session_id"`
	Source         string          `json:"source"`
	ToolName       string          `json:"tool_name"`
	StopHookActive bool            `json:"stop_hook_active"`
	ToolInput      json.RawMessage `json:"tool_input"`
	ToolResponse   json.RawMessage `json:"tool_response"`
}

// toolInput and toolResponse: the Bash and Edit/Write fields; another tool's shape leaves them empty.
type toolInput struct {
	Command  string `json:"command"`
	FilePath string `json:"file_path"`
}

type toolResponse struct {
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	Interrupted bool   `json:"interrupted"`
}

// readHookInput reads the event; an unreadable one is empty, as the bash's jq … || true.
func readHookInput() hookInput {
	var in hookInput
	b, _ := io.ReadAll(io.LimitReader(host.Stdin, 16<<20))
	_ = json.Unmarshal(b, &in)
	return in
}

// hookEnv is a hook's env: the config's settings, or the defaults when the config is broken (a hook still finds its
// note: the note is found from the folder, not from the config) and the error, which the Stop hook reports once.
type hookEnv struct {
	*env
	in        hookInput
	configErr error
}

func newHookEnv(in hookInput, errw io.Writer) *hookEnv {
	c, err := config.Load(host.Getenv)
	if err != nil {
		c = config.Default(host.Getenv("HOME"))
	}
	e := config.FromEnv(host.Getenv, c)
	cwd := in.Cwd
	if cwd == "" {
		cwd, _ = host.Getwd()
	}
	return &hookEnv{env: preferHere(&env{Env: e, st: store.New(e.Roots, e.Notes...), out: io.Discard, errw: errw, cwd: cwd}),
		in: in, configErr: err}
}

// note is the note of the session's folder, its text and its folder (.task/ is there in both layouts); "" outside
// task and epic folders.
func (h *hookEnv) note() (note, code, text string) {
	note, code = store.HookNote(h.cwd, host.Getenv("CLAUDE_PROJECT_DIR"))
	if note == "" {
		return "", "", ""
	}
	text, err := store.ReadNote(note)
	if err != nil {
		return "", "", ""
	}
	return note, code, text
}

// lintLine is the first line of `lint --brief` on the note ("" under the limit).
func (h *hookEnv) lintLine(note string) string {
	text, err := store.ReadNote(note)
	if err != nil {
		return ""
	}
	s, _ := memory.Lint(note, text, h.TaskKB, h.EpicKB, memory.LintBrief)
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// refreshNext rewrites the generated block under Next step (a task with a cycle state).
func (h *hookEnv) refreshNext(note string) {
	dir := filepath.Dir(note)
	if store.HasState(dir) {
		_ = h.st.Next(note, h.snapshot(dir).Block())
	}
}

// writeJSON prints v as jq -n does (two-space indent, no HTML escaping).
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// hookSessionStart gives a task's session its epic's digest and its cycle line (every source), and the note itself
// after a compaction or when it lives in the notes vault (the folder's CLAUDE.md cannot import it); an epic's
// session its note on the same terms. Ported from session-start.sh (dotfiles task/hooks).
func hookSessionStart(h *hookEnv, w *bytes.Buffer) error {
	note, code, text := h.note()
	if note == "" {
		return nil
	}
	source := h.in.Source
	if source == "" {
		source = "startup"
	}
	show := func(p, t string) {
		fmt.Fprintf(w, "\n<file path=\"%s\">\n%s\n</file>\n", p, strings.TrimRight(t, "\n"))
	}
	base := filepath.Base(note)
	vault := base != "TASK.md" && base != "EPIC.md"
	dir := filepath.Dir(note)
	if store.HookIsEpic(note) {
		switch {
		case source == "compact":
			fmt.Fprintf(w, "The conversation was compacted. Current epic memory (%s; each task has its own note):\n", note)
			show(note, text)
		case vault:
			fmt.Fprint(w, "The epic's note (outside this folder in the notes vault; read and edit it there; each task has its own note):\n")
			show(note, text)
		}
		return nil
	}
	epic := store.HookEpicNote(memory.FrontMatter(text, "epic"), note, code)
	const belongs = "This task belongs to an epic; its shared decisions apply here (they change: re-read the file when in doubt):\n"
	switch {
	case source == "compact":
		fmt.Fprintf(w, "The conversation was compacted. Current task memory (%s is the source of truth; keep it updated):\n", note)
		show(note, text)
	case vault:
		fmt.Fprint(w, "The task's note (the source of truth for this task, outside this folder in the notes vault; read and edit it there, keep it updated):\n")
		show(note, text)
		fmt.Fprint(w, "\n"+belongs)
	default:
		fmt.Fprint(w, belongs)
	}
	if epic != "" {
		if t, err := store.ReadNote(epic); err == nil {
			fmt.Fprintf(w, "\n<file path=\"%s\" part=\"title, Goal, Shared decisions\">\n%s\n</file>\n", epic, memory.EpicDigest(t))
		}
	}
	if store.HasState(dir) {
		st, _ := h.st.State(dir)
		_ = store.StageStarted(dir, store.StageKey(memory.TaskStage(text, string(st.Stage)), st.Rounds), memory.FirstLine(text), false)
		fmt.Fprintf(w, "\nTask cycle now: %s (details: %[2]s accept . list, %[2]s finding . list).\n", h.snapshot(dir).Line(), prog())
	}
	return nil
}

// hookPostTool writes what code can see, so the agent does not run `task log` / `task lint`: after a Bash command, a
// push, a PR opened or a green test run (each the same line twice written once); after an Edit/Write of the note,
// the Log rotation, the generated Next step block and the size check (one short line to the agent over the limit).
// Ported from post-tool.sh (dotfiles task/hooks).
func hookPostTool(h *hookEnv, w *bytes.Buffer) error {
	if host.Getenv("TASK_POST_HOOK") == "off" {
		return nil
	}
	note, _, _ := h.note()
	if note == "" || store.HookIsEpic(note) {
		return nil
	}
	dir := filepath.Dir(note)
	if fi, err := os.Stat(filepath.Dir(store.Path(dir, store.StateFile))); err != nil || !fi.IsDir() {
		return nil
	}
	var ti toolInput
	_ = json.Unmarshal(h.in.ToolInput, &ti)
	switch h.in.ToolName {
	case "Bash":
		var tr toolResponse
		_ = json.Unmarshal(h.in.ToolResponse, &tr)
		if tr.Interrupted {
			return nil
		}
		return h.logBash(note, dir, ti.Command, tr.Stdout+"\n"+tr.Stderr)
	case "Edit", "Write", "MultiEdit":
		return h.noteEdited(note, ti.FilePath, w)
	}
	return nil
}

// logBash writes the Log lines a Bash command earned.
func (h *hookEnv) logBash(note, dir, cmd, out string) error {
	once := func(kind, text string) error {
		_, err := h.st.LogOnce(dir, note, kind, text, host.Now(), h.LogKeep)
		return err
	}
	top := store.Toplevel(shellcmd.Dir(cmd, h.cwd, host.Getenv("HOME")))
	if shellcmd.Push(cmd, out) && top != "" {
		if err := once("push", fmt.Sprintf("pushed %s %s @%s", filepath.Base(top), store.Branch(top), store.HeadSHA(top))); err != nil {
			return err
		}
	}
	if url := shellcmd.PR(cmd, out); url != "" {
		if err := once("pr", "PR opened: "+url); err != nil {
			return err
		}
	}
	if run, ok := shellcmd.Test(cmd, out); ok {
		if top != "" {
			return once("test", fmt.Sprintf("tests green in %s @%s: %s", filepath.Base(top), store.HeadSHA(top), run))
		}
		return once("test", "tests green: "+run)
	}
	return nil
}

// noteEdited keeps the note in shape after the agent edited it.
func (h *hookEnv) noteEdited(note, file string, w *bytes.Buffer) error {
	if file == "" {
		return nil
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(h.cwd, file)
	}
	fd, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return nil
	}
	nd, err := filepath.EvalSymlinks(filepath.Dir(note))
	if err != nil || filepath.Join(fd, filepath.Base(file)) != filepath.Join(nd, filepath.Base(note)) {
		return nil
	}
	_, _ = h.st.Rotate(note, h.LogKeep, false)
	h.refreshNext(note)
	lint := h.lintLine(note)
	if lint == "" {
		return nil
	}
	type specific struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	}
	return writeJSON(w, struct {
		HookSpecificOutput specific `json:"hookSpecificOutput"`
	}{specific{"PostToolUse", lint + ". Move long sections (PR reviews, inventories) to analises/<topic>.md with a one-line link; keep Next step short."}})
}

// hookStop, once per stage and round, before the agent stops, reminds it to rewrite the first line of Next step (the
// block under it is refreshed on every stop), the change map's statuses when there is one, and to call `task ready`
// when the stage's work is done (and, past the size limit, to move long sections out of the note); a broken config
// is said once. It never loops: nothing while a Stop hook is already active, outside task folders, without a cycle
// state, on an exit (done / discarded / paused), when this stage was already reminded, or when the agent already did
// what it asks: task ready ran, or Next step's first line changed, in this stage and round.
// Ported from stop-reminder.sh (dotfiles task/hooks).
func hookStop(h *hookEnv, w *bytes.Buffer) error {
	if host.Getenv("TASK_STOP_HOOK") == "off" {
		return nil
	}
	note, _, text := h.note()
	if note == "" || store.HookIsEpic(note) {
		return nil
	}
	dir := filepath.Dir(note)
	if !store.HasState(dir) {
		return nil
	}
	st, _ := h.st.State(dir)
	stage := memory.TaskStage(text, string(st.Stage))
	key := store.StageKey(stage, st.Rounds)
	moved := store.TakeMoved(dir, h.in.Session, key) // taken in the turn this hook asked for too: it is this stop's
	if moved {                                       // what the mover wrote in Next step after its task ready is not the new stage's agent's work
		_ = store.StageStarted(dir, key, memory.FirstLine(text), true)
	}
	if h.in.StopHookActive {
		return nil
	}
	switch stage {
	case "done", "discarded", "paused", "descartada", "pausada":
		return nil
	}
	h.refreshNext(note)
	block := func(reason string) error {
		return writeJSON(w, struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}{"block", reason})
	}
	const broken = "config-broken-reminded"
	if h.configErr == nil {
		_ = store.Unmark(dir, broken)
	} else if first, err := store.Mark(dir, broken); err == nil && first {
		msg, _, _ := strings.Cut(h.configErr.Error(), "\n")
		return block(fmt.Sprintf("baton's config is invalid, so every baton command fails (the hooks' Log lines included): %s: %s. Tell the user (baton config check); do not edit their config yourself. Then stop.", prog(), msg))
	}
	if moved || store.NextChanged(dir, key, memory.FirstLine(text)) {
		return nil // the agent did its part already: a reminder is a turn for nothing
	}
	if first, err := store.Remind(dir, key); err != nil || !first {
		return err
	}
	var reason string
	if stage == "" {
		reason = "Task cycle: this task has no stage yet. Before you stop, propose one with task ready . <stage> --note \"<why>\", judging only the development work (plan written? code done? tests passing? QA running?), never the PR or the Azure/GitHub state. Then stop."
	} else {
		mapClause := ""
		if fi, err := os.Stat(store.Path(dir, store.MapFile)); err == nil && fi.Size() > 0 {
			mapClause = ", set the statuses of the change map nodes you worked on (task map . set <node> doing|done|failed)"
		}
		reason = fmt.Sprintf("Task cycle (stage %s, round %d): before you stop, rewrite the first line of TASK.md's Next step: one sentence in English on where it stands and what comes next (the block under it is written by task; talk to the user in their own language)%s, and if the %s work is done call task ready . <next> --note \"<what is done>\". If nothing changed, just stop.", stage, st.Rounds, mapClause, stage)
	}
	reason = cycle.Named(reason, prog())
	if lint := h.lintLine(note); lint != "" {
		reason += " Also: " + lint + ". Move long sections (PR reviews, inventories) to analises/*.md with a link; keep Next step short."
	}
	return block(reason)
}
