package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
)

// staleAgent: an entry not updated for this long is a session that ended without its SessionEnd hook.
const staleAgent = 7 * 24 * time.Hour

func init() {
	register(Command{Name: "hook", Usage: "hook agent-state",
		Summary: "Claude Code hooks: agent-state records the agent's status from the event on stdin (tmux, none)",
		Run:     runHook})
}

// runHook runs a Claude Code hook. A hook never fails the agent's session: a problem goes to stderr (which Claude
// Code ignores when the hook exits 0) and the command exits 0.
func runHook(args []string, _, errw io.Writer) error {
	if len(args) != 1 || args[0] != "agent-state" {
		return fmt.Errorf("usage: %s hook agent-state", prog())
	}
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
