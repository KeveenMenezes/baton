// Package agent is the port to the coding-agent runtime (Claude Code today): how a role agent is started or
// resumed, and where its session id comes from. Adapters live in subpackages (agent/claude).
package agent

import "github.com/KeveenMenezes/baton/internal/model"

// Spec says how to start one role agent for a task or an epic.
type Spec struct {
	Role    model.Role
	Dir     string // the working folder
	Session string // resume this session when set
	Prompt  string // the role's briefing
	Effort  string // low | medium | high
}

// Runtime turns a Spec into the command line the multiplexer runs.
type Runtime interface {
	Name() string
	Command(s Spec) []string
}
