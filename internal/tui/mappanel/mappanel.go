// Package mappanel is the change map panel (`map <id> render --watch`): the map drawn by mapgraph under the task's
// title, redrawn when map.json changes or the pane is resized. Ported from map_frame and map_key (dotfiles
// task/cycle.sh).
package mappanel

import (
	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/mapgraph"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
)

// Help is the ? line.
const Help = "map: A ──> B = A depends on B · r redraw · ctrl-c close · statuses change with map <id> set"

// Frame is the map for a pane of cols × lines (one line kept for the prompt, as the bash map_frame).
func Frame(m cycle.Map, title, prog string, cols, lines int) string {
	return mapgraph.Render(m, mapgraph.Options{Cols: cols, Lines: lines - 1, Title: title, Color: true, Prog: prog})
}

// Key is the panel's only key besides r: ? shows what the arrows mean.
func Key(k string) tea.Cmd {
	if k == "?" {
		return panel.Say(Help)
	}
	return nil
}
