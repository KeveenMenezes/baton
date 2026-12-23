// Package agent is the port to the coding-agent runtime (Claude Code today): the arguments that start or resume a
// role agent, and the names baton gives agents. Adapters live in subpackages (agent/claude).
package agent

import (
	"strings"
	"unicode"

	"github.com/KeveenMenezes/baton/internal/model"
	"golang.org/x/text/unicode/norm"
)

// Spec says how to start one role agent for a task or an epic.
type Spec struct {
	Role     model.Role
	Label    string // the task's or epic's label ("6424 · x"): the session is named "<label> · <role>"
	RolesDir string // the folder of the role prompts (<role>.md), settings-200k.json and settings-1m.json
	Session  string // the session id
	Resume   bool   // the session has a transcript: resume it, else start a new one with that id
	Model    string // TASK_MODEL_<role>, "" for the default
	Effort   string // TASK_EFFORT_<role>, "" for the default
	Window1M bool   // TASK_1M_<role>=1: keep the 1M window (settings-1m.json, else settings-200k.json)
	// Dirs are more working folders: the note's folder when the note is in the vault (ADR 0007), so the agent reads
	// and edits it without a prompt. On the command line, not in .claude/settings.json: a folder whose settings add
	// directories makes Claude ask the trust question in every new task folder.
	Dirs []string
}

// Runtime turns a Spec into the arguments the multiplexer starts the agent with (after its kind).
type Runtime interface {
	Name() string // the multiplexer's agent kind: claude
	Args(s Spec) []string
}

// Short is a role's suffix in an agent name. Ported from role_short (dotfiles task/epic.sh).
func Short(r model.Role) string {
	switch r {
	case model.RoleImplementer:
		return "impl"
	case model.RoleTester:
		return "test"
	case model.RoleReviewer:
		return "rev"
	case model.RoleController:
		return "ctl"
	}
	return ""
}

// TaskName is the herdr agent name of a task's role: "t<slug of the ticket key, else the id>-<short>", the key
// being what follows the ticket's last "/" (owner/repo#12 → repo#12). Ported from agent_name_for (task/epic.sh).
func TaskName(id, ticket string, r model.Role) string {
	key := ticket[strings.LastIndex(ticket, "/")+1:]
	if key == "" {
		key = id
	}
	return "t" + cut(Slugify(key), 24) + "-" + Short(r)
}

// EpicName is the herdr agent name of an epic's controller: "e<slug of the ref key, else the id>-ctl", the key
// being what follows the ref's last "/" ("-" or empty: none). Ported from agent_name_for (task/epic.sh).
func EpicName(id, ref string) string {
	key := ref[strings.LastIndex(ref, "/")+1:]
	if key == "" || key == "-" {
		key = id
	}
	return "e" + cut(Slugify(key), 24) + "-" + Short(model.RoleController)
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Slugify lowercases, strips accents and joins words with "-", at most 40 bytes ("Ação de Teste" → acao-de-teste).
// Ported from slugify (dotfiles task/lib.sh).
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case unicode.In(r, unicode.M): // \pM
		default:
			dash = true
		}
	}
	return strings.TrimRight(cut(b.String(), 40), "-")
}
