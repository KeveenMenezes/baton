# Architecture

## Shape
Ports and adapters with a pure core. The CLI is a thin shell; the domain does not know which multiplexer,
tracker or agent runtime is in use.

```mermaid
flowchart LR
  cli[internal/cli] --> store & tracker & mux & agent & screen & watch & board & mapgraph & stats & cycle & memory & config
  screen[internal/screen] --> cycle & mux & agent & board
  watch[internal/watch] --> store & mux
  board[internal/board] --> model & mux
  mapgraph[internal/mapgraph] --> cycle
  stats[internal/stats]
  store[internal/store] --> model & cycle & memory & config
  tracker[internal/tracker] --> model
  mux[internal/mux] --> model
  agent[internal/agent] --> model
  cycle[internal/cycle] --> model
  memory[internal/memory]
  model[internal/model]
```

| Package | Role | May import (ours) | I/O |
|---|---|---|---|
| `cmd/baton` | entry point | `internal/cli` | – |
| `internal/cli` | commands, help, output | any `internal/` | stdout/stderr |
| `internal/model` | domain types | – | none |
| `internal/cycle` | build → check → ship | `model` | none |
| `internal/memory` | Log rotation, size limits, front matter and section reads | – | none |
| `internal/stats` | `stats`: token use per session from the agent runtime's transcripts, the task cycle's numbers, the agents' task calls (stats.py's JSON and text); reads the notes read-only, `--save` writes through `store` | – | reads transcripts and notes |
| `internal/mapgraph` | `map render`: layered drawing of the change map in box characters (no graph-easy), work order, legend | `cycle`, `model` | none |
| `internal/board` | the rows of `status` and `list` (JSON and text) from tasks + a mux snapshot | `model`, `mux` (types) | none |
| `internal/config` | `config.toml` (spaces, mux, roles, limits, watch; `Load`, `Parse`, `Init`) and `Env`: each setting from the environment, else the file, else its default, with its source (ADR 0006) | – | reads the config file; `init` writes it |
| `internal/store` | notes + state | `model`, `cycle`, `memory`, `config` | notes folder |
| `internal/tracker[/…]` | the port (`Item`, `Start`, `PRLine`); `github/` (gh with the folder's account: PR line, issue, start = assign + linked branch), `azure/` (Boards REST with a token from az, sent in a header, never on a command line), `prcache/` (the PR line cache, the bash's files), `fake/` | `model`, `config` | network via adapters, cache files |
| `internal/screen` | runs the cycle's effects on the multiplexer (stage tokens, ready notification, role agents parked, started and briefed); hands the rest back to the bash (ADR 0005) | `model`, `cycle`, `board`, `mux`, `agent`, `config` | through the ports; the notes through an interface |
| `internal/watch` | `baton watch`: the daemon's loop and stamps, the blocked-agent notification, the ship tick; adapters `bash/` (the task commands it still runs: epic sync, autopark, `__cycle-tick`) and `launchd/` (install, uninstall, status) | `model`, `config`, `memory`, `mux`, `store` | the cache folder (`~/.cache/task`), `task` subprocesses, `plutil`/`launchctl` |
| `internal/mux[/…]` | the port (snapshot, tabs, panes, sidebar tokens, notifications, focus, agents); `herdr/` (the herdr CLI, JSON), `none/` (prints what it would run), `fake/` (in memory, for tests); tmux later | `model`, `config` | processes via adapters |
| `internal/agent[/…]` | the agent names and the runtime port; `claude/` (Claude Code's command line for a role) | `model`, `config` | builds command lines |

The table is enforced by `internal/archtest`.

## Data on disk
**Today** (Fase 2) baton reads and writes the layout of the bash `task`, under the roots in `BATON_ROOTS`
(colon-separated; else every space's root in `~/.config/baton/config.toml`, ADR 0006):
```
<root>/<id>/TASK.md                the task's note: Context, Plan, Decisions, Next step, Log
<root>/<id>/LOG.md                 older Log entries (memory.Rotate moves them)
<root>/<id>/.task/state.json       stage, rounds, stage_log, ready proposal, plan approval, check decision
<root>/<id>/.task/acceptance.json  acceptance criteria (only the tester flips them)
<root>/<id>/.task/review.json      review findings
<root>/<id>/.task/map.json         the change map
<root>/_epics/<id>/EPIC.md         the epic: goal, shared decisions (+ its LOG.md)
${XDG_CACHE_HOME:-~/.cache}/task/pr/<worktree, / → _>  the last PR line of a worktree (TASK_PR_CACHE_TTL)
```
A task is named by its id, `.` (the current folder) or a folder. While the bash still writes these files the store
takes the bash's locks and formats and keeps unknown keys (ADR 0004).

**Next** (Fase 3) notes and code live apart (ADR 0002):
```
<notes>/tasks/<id>/<id>.md         the task's note: front matter (stage, epic: "[[<epic>]]", ticket, repos…) + memory
<notes>/tasks/<id>/<id>.log.md     older Log entries
<notes>/tasks/<id>/.task/          cycle history, acceptance criteria, review findings, change map, PR cache
<notes>/epics/<id>/<id>.md         the epic: goal, shared decisions
<worktrees>/<id>/<repo>            one git worktree per repository; the agent runs here
```
The front matter is the single source of the fields people query (Obsidian Bases, the board); only baton writes it.

## Agents and hooks
baton starts role agents through `agent.Runtime` in panes from `mux.Mux`. Agent hooks (session start, stop,
post-tool) call back into baton to inject context and record milestones, so agents do not have to.

## Background work
`baton watch` (a launchd/systemd user service) syncs epics, parks idle tasks, refreshes PRs and notifies when an
agent is blocked; nothing depends on a panel being open.

## The seam with the bash `task` (Fase 2)
The bash `task` calls baton for its data and cycle commands (`task/baton.sh` in the dotfiles; `TASK_BATON=0`
turns it off). A cycle move returns effects that need the multiplexer (relabel a workspace, open or park a role
agent, brief, notify, close). `internal/screen` runs the ones that find the task already on herdr (relabel,
notify-ready, say-implementer, park-role, brief, roles; ADR 0005); the rest (exit, start-tester, map-pane, and any
that would open the task on screen), and every effect after the first that goes back, are appended to the
`BATON_EFFECTS` file, `["<id>","<kind>",args…]` a line, and the bash runs them after baton exits (ADR 0004).
`baton watch` is the daemon in place of `task watch`: native loop, stamps, blocked-agent notifications and ship
tick; `epic sync`, `autopark` and the PR sync run as `task` subprocesses. `internal/cli/host.go` holds what a command takes from the process
(environment, working folder, clock, the yes/no prompt), so the commands are tested without one.

Every variable below wins over `config.toml` (ADR 0006); `baton config show` prints each setting the file can hold
with its source.

| Variable | Meaning |
|---|---|
| `BATON_CONFIG` | the config file (default `${XDG_CONFIG_HOME:-~/.config}/baton/config.toml`) |
| `BATON_ROOTS` | notes roots, colon-separated (with it the file's `[[spaces]]` are left out whole) |
| `BATON_SPACES` | the roots' names, colon-separated |
| `BATON_EFFECTS` | file the effects are appended to (none: dropped) |
| `BATON_PROG` | the program name in messages (`task` when the bash calls) |
| `BATON_LOG_KEEP` / `TASK_LOG_KEEP` | Log entries a note keeps (default 8) |
| `TASK_MD_MAX_KB` / `EPIC_MD_MAX_KB` | note size limits for `lint` (12 / 10) |
| `TASK_STAGE_BY` | who a stage move is recorded as (default `user`) |
| `TASK_BATON_EFFECTS` | `bash`: every effect goes back to the bash (baton runs none) |
| `BATON_MUX` | `herdr` (default) or `none` (no multiplexer: effects go back to the bash) |
| `HERDR_BIN_PATH` | the herdr binary (default `herdr` on `PATH`) |
| `TASK_BIN` | the bash `task` that `baton watch` calls for the steps still in bash |
| `TASK_WATCH_INTERVAL` / `TASK_WATCH_SYNC_EVERY` / `TASK_AUTOPARK_EVERY` / `TASK_PR_CACHE_TTL` | watch timings in seconds (60 / 900 / 900 / 300); `baton watch install` puts them in the launchd agent when set |
