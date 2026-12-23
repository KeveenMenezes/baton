package assets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// SettingsOpts is what a machine adds to the settings.json template.
type SettingsOpts struct {
	// AgentState keeps the agent-state hook: the registry of tmux and none (ADR 0009). herdr knows its agents by
	// itself, and the hook would run on every tool call for nobody.
	AgentState bool
	// Binaries are the absolute paths of the installed task and baton: their close is denied too (a rule for the
	// bare name does not match a path).
	Binaries []string
}

const agentStateHook = " hook agent-state"

// Settings is the .claude/settings.json of a task or epic folder: the template t (the embedded one or its override)
// with the machine's part. The rest of an override is kept as it is.
func Settings(t string, o SettingsOpts) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(t), &root); err != nil {
		return nil, fmt.Errorf("the settings.json template: %w", err)
	}
	if hooks, ok := root["hooks"].(map[string]any); ok && !o.AgentState {
		dropAgentState(hooks)
	}
	if len(o.Binaries) > 0 {
		perms, ok := root["permissions"].(map[string]any)
		if !ok {
			perms = map[string]any{}
			root["permissions"] = perms
		}
		deny, _ := perms["deny"].([]any)
		for _, b := range o.Binaries {
			deny = append(deny, "Bash("+b+" close:*)")
		}
		perms["deny"] = deny
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// dropAgentState removes the agent-state commands, then the groups and the events left with none.
func dropAgentState(hooks map[string]any) {
	for ev, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, g := range groups {
			group, ok := g.(map[string]any)
			cmds, ok2 := group["hooks"].([]any)
			if !ok || !ok2 {
				kept = append(kept, g)
				continue
			}
			var rest []any
			for _, c := range cmds {
				m, _ := c.(map[string]any)
				if s, _ := m["command"].(string); !strings.HasSuffix(strings.TrimSpace(s), agentStateHook) {
					rest = append(rest, c)
				}
			}
			if len(rest) > 0 {
				group["hooks"] = rest
				kept = append(kept, group)
			}
		}
		if len(kept) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = kept
		}
	}
}
