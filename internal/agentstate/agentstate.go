// Package agentstate is the local registry of coding agents for the multiplexers that do not track them (tmux,
// none): Claude Code's hooks report each session's events (`baton hook agent-state`), the registry keeps one file
// per session with its status (working, idle, blocked), folder and pane, and the mux adapters read it into their
// snapshot. herdr tracks its agents itself and does not need it (ADR 0008).
package agentstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The statuses an entry takes; the same strings as the mux port's.
const (
	Idle    = "idle"
	Working = "working"
	Blocked = "blocked"
)

// Event is what a hook receives on stdin from Claude Code (the fields the registry reads).
type Event struct {
	Name             string `json:"hook_event_name"`
	Session          string `json:"session_id"`
	Cwd              string `json:"cwd"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
}

// Entry is one agent session as the registry keeps it.
type Entry struct {
	Session string    `json:"session"`
	Status  string    `json:"status"`
	Cwd     string    `json:"cwd"`
	Pane    string    `json:"pane,omitempty"` // $TMUX_PANE (%3) when the agent runs in tmux
	Tmux    string    `json:"tmux,omitempty"` // the tmux server: "socket,pid" (the first two fields of $TMUX)
	Name    string    `json:"name,omitempty"` // $BATON_AGENT: the name baton gave the agent when it started it
	Event   string    `json:"event"`          // the last event
	Updated time.Time `json:"updated"`
}

// Change is what an event does to an entry.
type Change int

// The changes Next returns.
const (
	Keep   Change = iota // nothing to write (an event the registry does not follow)
	Set                  // write the entry with the new status
	Remove               // the session ended: drop the entry
)

// Next is the status an event leaves a session in. A permission prompt or a question blocks the agent on the user;
// the idle prompt ("waiting for your input") and Stop leave it idle; the user's prompt and any tool use set it to
// working again (PostToolUse also ends a block once the user allowed the tool).
func Next(ev Event, prev string) (string, Change) {
	switch ev.Name {
	case "SessionStart", "Stop":
		return Idle, Set
	case "UserPromptSubmit", "PreToolUse", "PostToolUse":
		return Working, Set
	case "PermissionRequest":
		return Blocked, Set
	case "Notification":
		switch ev.NotificationType {
		case "permission_prompt", "elicitation_dialog":
			return Blocked, Set
		case "idle_prompt":
			return Idle, Set
		case "":
			// older Claude Code: no type, only the message ("Claude needs your permission to use Bash")
			if strings.Contains(strings.ToLower(ev.Message), "permission") {
				return Blocked, Set
			}
			if strings.Contains(strings.ToLower(ev.Message), "waiting for your input") {
				return Idle, Set
			}
		}
		return prev, Keep
	case "SessionEnd":
		return "", Remove
	}
	return prev, Keep
}

// Registry is the folder of entries, one JSON file per session.
type Registry struct {
	Dir string
	Now func() time.Time
	// Alive says whether a process runs (nil: a signal 0 to it): Prune drops the entries of a tmux server that is gone.
	Alive func(pid int) bool
}

// Dir is the registry's folder: $BATON_STATE_DIR/agents, else $XDG_STATE_HOME/baton/agents, else
// ~/.local/state/baton/agents; "" with no home (no registry).
func Dir(getenv func(string) string) string {
	if d := getenv("BATON_STATE_DIR"); d != "" {
		return filepath.Join(d, "agents")
	}
	if d := getenv("XDG_STATE_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "baton", "agents")
	}
	if h := getenv("HOME"); filepath.IsAbs(h) {
		return filepath.Join(h, ".local", "state", "baton", "agents")
	}
	return ""
}

// sessionRx keeps a session id a plain file name.
var sessionRx = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (r Registry) path(session string) string { return filepath.Join(r.Dir, session+".json") }

// Where is what the hook knows of the agent's place besides the event: its tmux pane and server, and its name.
type Where struct{ Pane, Tmux, Name string }

// WhereFrom reads the place from the hook's environment ($TMUX_PANE, $TMUX, $BATON_AGENT).
func WhereFrom(getenv func(string) string) Where {
	server := ""
	if f := strings.Split(getenv("TMUX"), ","); len(f) >= 2 && f[0] != "" { // socket,server pid,session
		server = f[0] + "," + f[1]
	}
	return Where{Pane: getenv("TMUX_PANE"), Tmux: server, Name: getenv("BATON_AGENT")}
}

// Apply records an event. An event without a session id, or one the registry does not follow, writes nothing; the
// write is atomic (a temp file renamed over the entry), so a reader never sees half an entry.
func (r Registry) Apply(ev Event, w Where) error {
	if r.Dir == "" || !sessionRx.MatchString(ev.Session) {
		return nil
	}
	prev, _ := r.Get(ev.Session)
	status, ch := Next(ev, prev.Status)
	switch ch {
	case Keep:
		return nil
	case Remove:
		if err := os.Remove(r.path(ev.Session)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove agent %s: %w", ev.Session, err)
		}
		return nil
	}
	e := Entry{Session: ev.Session, Status: status, Cwd: ev.Cwd, Pane: w.Pane, Tmux: w.Tmux, Name: w.Name,
		Event: ev.Name, Updated: r.now()}
	if e.Cwd == "" {
		e.Cwd = prev.Cwd
	}
	if e.Name == "" {
		e.Name = prev.Name
	}
	if e.Pane == "" {
		e.Pane, e.Tmux = prev.Pane, prev.Tmux
	}
	return r.write(e)
}

func (r Registry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r Registry) write(e Entry) error {
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return fmt.Errorf("agent registry %s: %w", r.Dir, err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("agent %s: %w", e.Session, err)
	}
	f, err := os.CreateTemp(r.Dir, "."+e.Session+".*")
	if err != nil {
		return fmt.Errorf("agent %s: %w", e.Session, err)
	}
	_, werr := f.Write(append(b, '\n'))
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(f.Name(), r.path(e.Session))
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("agent %s: %w", e.Session, werr)
	}
	return nil
}

// Get reads one session's entry.
func (r Registry) Get(session string) (Entry, error) {
	if !sessionRx.MatchString(session) {
		return Entry{}, os.ErrNotExist
	}
	b, err := os.ReadFile(r.path(session))
	if err != nil {
		return Entry{}, err
	}
	var e Entry
	if err := json.Unmarshal(b, &e); err != nil {
		return Entry{}, fmt.Errorf("agent %s: %w", session, err)
	}
	return e, nil
}

// List reads every entry, the newest first; an unreadable file is skipped. A missing folder is an empty registry.
func (r Registry) List() ([]Entry, error) {
	if r.Dir == "" {
		return nil, nil
	}
	ents, err := os.ReadDir(r.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agent registry %s: %w", r.Dir, err)
	}
	var out []Entry
	for _, d := range ents {
		n := d.Name()
		if d.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".json") {
			continue
		}
		if e, err := r.Get(strings.TrimSuffix(n, ".json")); err == nil {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// Prune removes the entries of sessions that ended without their SessionEnd hook: in tmux the ones whose server is
// gone (a live server's panes are checked by the tmux adapter, whatever the entry's age: an agent may wait on the
// user for days); elsewhere (mux none: nothing to check them against) the ones not updated for maxAge. A session
// still running writes its entry again at its next event.
func (r Registry) Prune(maxAge time.Duration) {
	es, _ := r.List()
	alive := r.Alive
	if alive == nil {
		alive = processAlive
	}
	for _, e := range es {
		if e.Tmux != "" { // tmux: its pane says (the adapter); here only a server that is gone
			if pid, err := strconv.Atoi(e.Tmux[strings.LastIndex(e.Tmux, ",")+1:]); err == nil && pid > 0 && !alive(pid) {
				_ = r.Forget(e.Session)
			}
			continue
		}
		if r.now().Sub(e.Updated) > maxAge {
			_ = r.Forget(e.Session)
		}
	}
}

// Forget removes a session's entry (an agent whose pane is gone).
func (r Registry) Forget(session string) error {
	if !sessionRx.MatchString(session) {
		return nil
	}
	if err := os.Remove(r.path(session)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove agent %s: %w", session, err)
	}
	return nil
}

