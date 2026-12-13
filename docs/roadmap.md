# Roadmap

baton replaced a bash tool (`task`, in a personal dotfiles repo) one command at a time (strangler); the bash was
retired in Phase 5c (ADR 0012) and `task` is now a link to `baton`.

1. **Automation first** (in the bash tool): hooks log milestones, briefings carry the cycle state, a watch daemon
   does syncs and notifications.
2. **Core in Go** (this repo): `model`, `store`, `cycle`, `memory`, `tracker`, `mapgraph`, `stats`; the most
   called commands first; the bash tool delegates them to baton.
   - 2a, done: `store` (today's layout, the bash locks), `memory`, `cycle` with effects (ADR 0004); `log lint
     rotate next summary accept finding stage ready approve map` (not `map render`).
   - 2b, done: `status`, `list` (a read-only herdr `Snapshot`), `map render` (own layered layout, no graph-easy),
     `stats`, `tracker` (GitHub via `gh`; Azure Boards over REST, the token in a header) and `status --pr` with the
     bash PR cache. Still in bash: `map render --watch`, opening and closing panes, the epic's GitHub sub-issues.
     Its criteria were run again on the main with herdr and config.toml in (task-v2-fixes): `map render` got two fixes
     (usage text, edges that swap rows in one gap).
3. **Storage and Obsidian**: notes apart from worktrees, wikilinks, Bases views; `baton doctor migrate`.
   - 3a, done: the notes move to a vault per space (`notes`, `BATON_NOTES`), the code folders stay; both layouts at
     once in `store` and the bash; `epic: "[[<epic>]]"`; the note reaches the agent through the SessionStart hook;
     `baton doctor migrate` (ADR 0007).
   - 3b, done: the stage in the front matter (its only home; `status:` derived, `parked:` a date apart), `repos:`
     and `prs:` written by the CLI, Obsidian Bases views (`baton doctor vault`), the epic's Tasks block as an
     embedded view, `baton doctor migrate` converting notes in place (ADR 0008).
4. **Decouple and port**: mux adapters herdr/tmux/none, agent runtime adapter, config.toml, Linux.
   - 4a, done: the `mux` port writes (herdr adapter, in-memory fake), `agent/claude`, `internal/screen` runs the
     cycle's effects on herdr (ADR 0005), `baton watch` with its launchd agent in place of `task watch`. Still in
     bash: opening, parking and closing tasks on screen, the preflight, the map pane, the steps `watch` runs as
     `task` subprocesses (epic sync, autopark, PR sync and nudge).
   - 4b, done: `config.toml` with spaces (`baton config path|show|check|init`; the environment still wins, so the
     bash passes its values; ADR 0006).
   - 4c, done: `mux = "tmux"|"none"` complete, the agents' state from Claude's hooks (`baton hook agent-state`,
     `internal/agentstate`), the preflight and the tester's tools in config.toml (`[[preflight]]`, `[roles.<role>]
     brief`, `baton preflight`, `start-tester` in Go), `baton watch install` as a `systemd --user` unit on Linux, a
     portability test and CI on ubuntu and macOS with tmux (ADR 0009). Left for 5: opening, parking and closing
     tasks on screen, the embedded roles/templates/hooks, the clean-account test and the release (goreleaser, tap).
5. **Retire the bash tool** (done): the task's life cycle in Go (new, open, park, close, agent, pr-body), roles, templates
   and hooks embedded with a user override, a clean Linux account, releases (goreleaser, Homebrew tap); TUI (board,
   hub, cycle panel) in Bubble Tea; the e2e in Go.
   - 5b, done: the screens in Bubble Tea (`internal/tui`, ADR 0010): `baton board` (`--once`/`--json` byte for byte
     the bash's), the cycle panel `baton cycle <id> --watch` and `--history [--json]` (loop.py), `baton map <id>
     render --watch`, `baton hub|pick` (the popup and the epic's hub pane) and `baton visual trail` (the herdr tab
     bar). Their actions (open, park, close, stage, agent, new, epic, move, relink…) run baton itself since 5a
     (ADR 0011; the few left, `cycle --key/--tick`, go to the bash `task` through `TASK_BIN`); the bash hands each
     screen to baton (`TASK_BATON=0` keeps its own, and every action in the bash).
     Left for 5c: `visual sync` (it renames workspaces and moves them between groups: the mux port needs both),
     `board --restart` and the hub's `--lines/--act/--preview` entry points the bash still serves.
   - 5a, done: the life cycle in Go (ADR 0011). The mux port gains workspaces, groups, renames, closes and pane
     moves (herdr, tmux, none); `internal/screen` holds the layout (`TaskUp`, park/WIP/busy, `Agent`, panels, bg and
     run tabs, relayout) and runs the `exit` and `map-pane` effects; `open`, `park`, `autopark`, `agent`, `bg`,
     `run-tab`, `panels`, `new` (references and wizard), `add-repo`, `close`, `path`, `epic …`, `move`, `relink`,
     `pr …`, `pr-body`, `issue-new`, `tickets`, `handoff` and `capture` are baton commands (worktrees through the new
     `vcs` port, issues/sub-issues/work items/reviews through `tracker`), `doctor` absorbs `relayout`,
     `compact-memory`, `migrate-stage` and `panels`, the watch's autopark, epic sync and ship tick run in-process,
     and the screens' actions run baton for a ported command. Roles and templates are embedded with overrides in
     `~/.config/baton/{roles,templates}/` (`doctor roles`); the hooks are `baton hook …` with the `.sh` as fallback
     (`doctor hooks [--apply]`). Left for 5c: the controller's agent with `epic open`, `epic pick`, the CLAUDE.md part
     of `task hooks`, `migrate-stage --unset-inferred|--to-3`, the e2e in Go.
   - 5c, done (ADR 0012): the e2e in Go (`internal/e2e`, the built binary in temporary roots):
     - goldens recorded from the bash in place of the parity scripts;
     - the cycle on mux none and tmux (CI, `BATON_E2E_TMUX=1`) and herdr (locally, `-tags herdr`, a server of its
       own);
     - both layouts and `doctor migrate`;
     - concurrent writers.

     `watch install` waits for launchd's asynchronous bootout; the release is ready (goreleaser, a workflow on `v*`
     tags, a Homebrew cask in the tap); the clean Linux account runs (`make linux-clean`, docs/linux-clean.md).
     What the bash still did moved here: `visual sync`/`visual report` (rename and group the workspaces through the
     mux port), the epic's controller agent, the CLAUDE.md part of `doctor hooks`, the map pane of `map add-node`,
     the popup's close. Every integration of the dotfiles (herdr, gh-dash, nvim, the Claude hooks, launchd/systemd,
     `pr-view`, `chrome-open`) calls the binary; `config.sh` became the dotfiles' `config.toml`; the bash is gone and
     `task` is a link to `baton` that keeps the bash's names (`internal/cli/legacy.go`). Retired with it, saying so:
     `migrate`, `migrate-stage --to-3|--lang-en|--unset-inferred`, `epic pick` and `board --restart` (the hub),
     `cycle --key|--tick` (the panel's keys run in-process).
