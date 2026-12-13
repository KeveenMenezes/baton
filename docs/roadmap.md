# Roadmap

baton replaces a bash tool (`task`, in a personal dotfiles repo) one command at a time (strangler).

1. **Automation first** (in the bash tool): hooks log milestones, briefings carry the cycle state, a watch daemon
   does syncs and notifications.
2. **Core in Go** (this repo): `model`, `store`, `cycle`, `memory`, `tracker`, `mapgraph`, `stats`; the most
   called commands first (`log lint stage ready approve accept finding status list map stats`); the bash tool
   delegates them to baton.
3. **Storage and Obsidian**: notes apart from worktrees, wikilinks, Bases views; `baton doctor migrate`.
4. **Decouple and port**: mux adapters herdr/tmux/none, agent runtime adapter, config.toml, Linux.
5. **Retire the bash tool**: TUI (board, hub, cycle panel) in Bubble Tea; the e2e in Go.
