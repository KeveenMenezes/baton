# Architecture

## Shape
Ports and adapters with a pure core. The CLI is a thin shell; the domain does not know which multiplexer,
tracker or agent runtime is in use.

```mermaid
flowchart LR
  cli[internal/cli] --> store & tracker & mux & agent & screen & watch & board & mapgraph & stats & tui & cycle & memory & config & preflight & agentstate & assets & shellcmd & vcs
  preflight[internal/preflight] --> config
  tui[internal/tui] --> board & cycle & mapgraph & memory & model
  screen[internal/screen] --> cycle & mux & agent & board
  watch[internal/watch] --> store & mux
  board[internal/board] --> model & mux
  mapgraph[internal/mapgraph] --> cycle
  stats[internal/stats]
  store[internal/store] --> model & cycle & memory & config
  tracker[internal/tracker] --> model
  mux[internal/mux] --> model & agentstate
  agentstate[internal/agentstate]
  vcs[internal/vcs]
  assets[internal/assets]
  shellcmd[internal/shellcmd]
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
| `internal/tui[/…]` | the live screens in Bubble Tea (ADR 0010): the palette, `Cut`, `Trail` (the herdr tab bar's `visual trail`), the action keys every screen shares and the verb of each (`keys.go`: `Act`, `StageMenu`, ADR 0014), the `Actions` port (`proc/` runs a program: the cli's adapter runs this binary, ADR 0012; `Fake`), `tuitest/` (goldens, keys, a model driven without timers); one subpackage per screen with a pure `Frame` and an `Update` tested by messages: `boardview/` (`board`), `panel/` (the loop the panels share: redraw when the inputs change, the message line, r; q is ignored, ctrl-c closes; while a key waits for a second one, the next key goes to the screen whatever it is, so q, r and esc cancel it), `cyclepanel/` (`cycle --watch`), `mappanel/` (`map render --watch`), `hub/` (`hub`/`pick`: the rows of tasks, epics and folders, the fuzzy search, the preview, the confirmations and pickers of each key, the `--pane` of an epic) | `model`, `cycle`, `board`, `mapgraph`, `memory` | the terminal (Bubble Tea); actions through the port |
| `internal/config` | `config.toml` (spaces, mux, roles, limits, watch; `Load`, `Parse`, `Init`) and `Env`: each setting from the environment, else the file, else its default, with its source (ADR 0006) | – | reads the config file; `init` writes it |
| `internal/e2e` | end-to-end tests of the built binary in temporary roots (test files only): the goldens recorded from the bash `task` before it was removed (`testdata/bash/`, recorded with `-bash <dotfiles>/bin/task`), the cycle, both layouts, concurrent writers; tmux with `BATON_E2E_TMUX=1`, herdr with the build tag `herdr` and `E2E_SESSION`, a real Claude with `BATON_E2E_CLAUDE=1` | – (runs `cmd/baton`) | temporary folders, the built binary, git, tmux/herdr when enabled |
| `internal/preflight` | the checks before the tester starts: the `[[preflight]]` list of `config.toml` (a shell command each, by space, with a timeout) and the GitHub check of the task's first repository (ADR 0009) | `config` | runs the checks (`sh -c`, `gh`) |
| `internal/store` | notes + state, in either layout (vault or old); `doctor migrate`'s plan and moves | `model`, `cycle`, `memory`, `config` | notes folder |
| `internal/tracker[/…]` | the port (`Item`, `Start`, `PRLine`, and for the life-cycle commands `Issues` (issues, sub-issues, a new issue), `Boards` (work items, a new one) and `Reviews` (a PR's comments and replies)); `github/` (gh with the folder's account: PR line, issue, start = assign + linked branch), `azure/` (Boards REST with a token from az, sent in a header, never on a command line), `prcache/` (the PR line cache, the bash's files), `fake/` | `model`, `config` | network via adapters, cache files |
| `internal/screen` | the task on screen (ADR 0011): where a task lives (`Places`; a workspace per task in its epic's group, or tabs in the epic's workspace without groups), `TaskUp`, park (refused while an agent works or a process runs, unless forced), WIP, `Agent`, the panels and the bg/run tabs, an epic's relayout (`RelayoutPlan`/`Relayout`); and the cycle's effects (stage tokens, ready notification, role agents parked, started and briefed, `exit`, `map-pane`; ADR 0005) | `model`, `cycle`, `board`, `mux`, `agent`, `config` | through the ports; the notes through an interface |
| `internal/watch` | `baton watch`: the daemon's loop and stamps, the blocked-agent notification, the ship tick; its steps (epic sync, autopark, `__cycle-tick`, settle) through the `Steps` port, run in this binary by the cli; adapters `launchd/` (macOS) and `systemd/` (Linux, a `systemd --user` unit) for install, uninstall, status (ADR 0009) | `model`, `config`, `memory`, `mux`, `store` | the cache folder (`~/.cache/task`), `plutil`/`launchctl`/`systemctl` |
| `internal/mux[/…]` | the port (snapshot, tabs, panes, sidebar tokens, notifications, focus, agents); `herdr/` (the herdr CLI, JSON), `tmux/` (sessions, windows and panes; labels and tokens in `@baton_*` options; the agents from the registry), `none/` (prints the command to start a role and the text to paste; the agents from the registry), `desktop/` (osascript / notify-send), `fake/` (in memory, for tests) (ADR 0009) | `model`, `config`, `agentstate` | processes via adapters |
| `internal/agentstate` | the agent registry: the status and session of each Claude Code session, from its hooks (`baton hook agent-state`), one JSON file per session under `$XDG_STATE_HOME/baton/agents` (ADR 0009) | – | the registry folder |
| `internal/vcs[/…]` | the port to git for the life-cycle commands (worktrees: add, remove, dirty count, branch, main clone, default base, the bootstrap script); `git/` (the git CLI), `fake/` (in memory, for tests) | – | processes via `git/` |
| `internal/assets` | the roles and templates baton ships, embedded (`embed`): the role prompts and the agents' `settings-200k.json`/`settings-1m.json` (the allowlist, the 1M window off or on; ADR 0013), the notes' and folders' templates (`TASK.md`, `EPIC.md`, `CLAUDE-*.md`, `.claude/settings.json`); `<name>` in `~/.config/baton/{roles,templates}/` replaces one, `<name>.local.md` is appended; `Materialize` writes the composed roles to `$XDG_STATE_HOME/baton/roles` for the agents (TASK_ROLES_DIR, when set, wins) | – | reads the override folder, writes the roles' state folder |
| `internal/shellcmd` | what a shell command an agent ran did, as the PostToolUse hook reads it: a `git push`, a `gh pr create` and its URL, a test run and whether its output shows a failure, the folder it ran in; quoted strings and heredocs never count (ported from `post-tool.sh`) | – | pure |
| `internal/agent[/…]` | the agent names and the runtime port; `claude/` (Claude Code's command line for a role) | `model`, `config` | builds command lines |

The table is enforced by `internal/archtest`.

## Data on disk
baton reads and writes the layout the bash `task` used (retired, ADR 0012), under the roots in `BATON_ROOTS` (colon-separated; else every
space's root in `~/.config/baton/config.toml`, ADR 0006). A space with a notes vault (`notes` in the file, or
`BATON_NOTES`, positional to `BATON_ROOTS`) keeps its notes there and its code in the root (ADR 0007):
```
<notes>/tasks/<id>/<id>.md         the task's note: front matter (stage, epic: "[[<epic>]]", ticket, repos, prs, parked, closed…), Context, Plan, Decisions, Next step, Log
<notes>/tasks/<id>/<id>.log.md     older Log entries (memory.Rotate moves them)
<notes>/tasks/<id>/.task/state.json       rounds, stage_log, ready proposal, plan approval, check decision, the commits under review and reviewed (the stage: the note's front matter, ADR 0008)
<notes>/tasks/<id>/.task/acceptance.json  acceptance criteria (only the tester flips them)
<notes>/tasks/<id>/.task/review.json      review findings
<notes>/tasks/<id>/.task/map.json         the change map
<notes>/epics/<id>/<id>.md         the epic: goal, its tasks (an embedded Bases view), shared decisions (+ its <id>.log.md)
<notes>/bases/tasks.base           the vault's views of the tasks (Obsidian Bases; baton doctor vault writes it)
<root>/<id>/<repo>                 one git worktree per repository, CLAUDE.md and .claude/: the agent runs here
<root>/_epics/<id>/                CLAUDE.md and .claude/: the controller runs here
${XDG_CACHE_HOME:-~/.cache}/task/pr/<worktree, / → _>  the last PR line of a worktree (TASK_PR_CACHE_TTL)
```
The old layout, for a space without a vault and for the notes not migrated yet, keeps everything in the root:
`<root>/<id>/TASK.md`, `LOG.md`, `.task/`, `analises/` beside the worktrees, `<root>/_epics/<id>/EPIC.md`. `store`
resolves the vault first, then the old layout, so both work at once; `baton doctor migrate` moves a task or an epic
from one to the other (`store.PlanAll`, `PlanEach`, `Migrate`; each space planned on its own, so an id two spaces
share, like their 0-loose epics, moves to each one's vault). An id found by name (a task, an epic) is looked
for in the space of the folder the command runs in first (`Store.Prefer`, set by the cli), then in the others; a
task's epic is looked for in the task's own space first (`Store.EpicIn`, `EpicNoteIn`), whatever the folder, so the
screen, the WIP count and the epic's Tasks block of a personal task are the personal 0-loose's even from a work folder. On
screen an epic's workspace is found by its names, so the epic of a later space whose id an earlier space has too
gets its space's name after the short one (`Loose (personal)`, `env.epicNames`; the hub uses the same names). A `store.Ref` carries `Dir` (the code folder),
`NoteDir` (where `.task/`, `analises/` and the log are) and `Note` (the note file). An agent of a vault task starts
with `--add-dir <NoteDir>` (`agent.Spec.Dirs`), and its CLAUDE.md names the note instead of importing it. The
cycle files' and notes' locks re-resolve the task by its id when the folder moved (`lockCycle`, `lockNote`), so a
writer that resolved the old layout before a migration writes to the vault.

A task is named by its id, `.` (the current folder: the code folder or anything under it, or the note's folder) or a
folder. The store takes the locks and the formats the bash used and keeps unknown keys (ADR 0004), so a folder the
bash wrote reads as before.

The front matter is the query surface (ADR 0008): a task's `stage:` lives only there (`store.UpdateState` writes it
under the note's lock and drops it from state.json; `store.State` overlays it), `status:` is derived
(`memory.TaskStatus`: closed with a `closed:` date, done on done/discarded, else active), and `repos:`/`prs:` are
inline lists only the CLI writes. Readers take the older format (`status:` plus the stage in state.json;
`memory.TaskStage`). Obsidian Bases, a core plugin, reads those fields: `<notes>/bases/tasks.base`
(`memory.TasksBase`) and the epic's embedded view (`memory.EpicTasksView`, `epic == this`), which replaces the
generated Tasks block in the vault. `baton doctor migrate` converts a note in place (`memory.TaskForVault`,
`EpicWithView`, state.json's stage dropped) and writes the `.base`; `baton doctor vault` writes it alone.

## Agents and hooks
baton starts role agents through `agent.Runtime` in panes from `mux.Mux`. Agent hooks (session start, stop,
post-tool) call back into baton to inject context and record milestones, so agents do not have to.

Each task's and epic's `.claude/settings.json` comes from the `settings.json` template (`internal/assets`, the same
for `new`, `epic new` and `doctor hooks`; `assets.Settings` fits it to the machine), denies running `task close`/`baton
close` to the agents, by name and by the installed path, and runs `"${BATON_BIN:-baton}" hook <event>` (stdin: Claude
Code's event). The commands an agent may run without asking are in the roles' `settings-200k.json` and
`settings-1m.json`, passed with `--settings`: Claude Code ignores a project's allow rules until the folder is trusted
(ADR 0013). The hooks find the note from the session's folder alone, in either
layout and with a broken config (`store.HookNote`: the vault note its CLAUDE.md names, else TASK.md / EPIC.md, up the
tree, else `CLAUDE_PROJECT_DIR`), and never fail the session (exit 0; a problem goes to stderr):

| hook | event | what it does |
|---|---|---|
| `session-start` | SessionStart | a task: the epic's title, Goal and Shared decisions (`memory.EpicDigest`) and the cycle line, plus the note after a compaction or when it is in the vault; an epic: its note on the same terms |
| `post-tool` | PostToolUse (Bash, Edit, Write, MultiEdit) | a Log line for a push, a PR opened or a green test run (`internal/shellcmd`; the same line twice is written once, `.task/autolog.json`); after an edit of the note: rotation, the Next step block, and one line to the agent over the size limit |
| `stop` | Stop | the Next step block refreshed; with a stage set, once per stage and round (`.task/reminded-<stage>-r<round>`) a reminder to rewrite Next step's first line, the change map and `task ready`; no turn when the agent already ran `task ready` (when that moved the stage, at that session's next stop too, `.task/stage-moved`) or changed that line since the stage started (`.task/next-<stage>-r<round>`); a broken config said once |
| `agent-state` | every event; not installed with `mux = herdr` | the agents' registry (ADR 0009) |

`baton doctor hooks [--apply]` brings every task's and epic's settings to the template (an archived epic's too,
`_epics/_archive/<id>`, when it has one: a session opened there still runs its hooks) and every task's and epic's
CLAUDE.md to its template (a dry run by default; `install.sh` in the dotfiles applies it).

The roles and templates are embedded (`internal/assets`); `~/.config/baton/roles/<name>.md` (or `templates/`)
replaces one and `<name>.local.md` is appended to it. An agent reads its role from a file, so baton writes the
composed roles to `$XDG_STATE_HOME/baton/roles/` (only when one changed) and starts the agent with it;
`TASK_ROLES_DIR`, when set, wins. `baton doctor roles` shows where each comes from.

## Background work
`baton watch` (a launchd/systemd user service) syncs epics, parks idle tasks, refreshes PRs, notifies when an
agent is blocked and settles what waits on nobody (a merged ship is done and closed, a held back tester or review
starts; ADR 0015); nothing depends on a panel being open.

## Effects and the life cycle
A cycle move returns effects that need the multiplexer (relabel a workspace, open or park a role agent, brief,
notify, exit, start the tester, the map pane). `internal/screen` runs them all (ADR 0005, 0011), the ones that open,
park or close a task through `screen.Desk`; an effect left unrun is a warning (`<id>: not run: <kind>`). The tests
record them instead: `BATON_EFFECTS` names a file they are appended to (`["<id>","<kind>",args…]` a line) and
`BATON_EFFECTS_ONLY=1` records without running. The bash `task` ran them from that file until Phase 5c (ADR 0004,
retired by ADR 0012).
`baton watch` is the daemon: native loop, stamps, blocked-agent notifications, the autopark, the epic sync and the
PR/ship tick, all in-process.

The task's life cycle (`open`, `park`, `autopark`, `agent`, `bg`, `run-tab`, `panels`, `doctor relayout`, …) is a
command each in `internal/cli`, over `internal/screen` (ADR 0011); `internal/cli/onscreen.go` builds the
`screen.Service` and implements `screen.Desk` (the notes, the Log, the commands a pane runs). The epic's controller
starts there too (`screen.Service.Controller`). The screens of `internal/tui` act through `proc.Task`
(`internal/cli/actions.go`): this binary, with `BATON_PROG` passed on. What they
run off screen gets `BATON_QUIET=1` and answers with one status line (`internal/cli/quiet.go`), which the hub shows
for 3 s or until the next key; only a failure takes its full screen, with long lines wrapped; a command on the pane's
terminal that fails waits there for enter, where its message is. Off a terminal, stderr never has colors.
`TestHubKeysReachTheCLI` runs what every hub key calls through the real parser. `internal/cli/host.go` holds what a command
takes from the process (environment, working folder, clock, the yes/no question), so the commands are tested without
one.

The user's moves go through one layer (ADR 0014): `baton act advance|stage|park|ask|undo` (`internal/cli/act.go`),
which never asks. A stage move or a park can be taken back for 60 seconds (`.task/undo.json`; `cycle.Undo`). A question
(`host.Ask`: one key, no terminal = no) is left for closing a task with an unmerged branch and for writes to GitHub or
Azure, and `--yes` answers it. Every command reads its flags with `e.parse`: any position, an unknown one is an error,
`-y` is `--yes` and `-n` is `--dry-run`; after `--` everything is text. A command with no dry run refuses the flag
(`tracker`). Two word their own errors (`map`, over the same parser, and `stats`), and `capture` and `log` take
their arguments as the text to note.

`task` is a link to `baton` (the dotfiles' `install.sh` makes it): run under that name, baton says `task` in its
messages (`BATON_PROG`) and takes the bash's old command names (`internal/cli/legacy.go`: `hooks` → `doctor hooks`,
`ls` → `list`, …); a name whose one-time job is done says it is retired.

Every variable below wins over `config.toml` (ADR 0006); `baton config show` prints each setting the file can hold
with its source.

| Variable | Meaning |
|---|---|
| `BATON_CONFIG` | the config file (default `${XDG_CONFIG_HOME:-~/.config}/baton/config.toml`) |
| `BATON_ROOTS` | notes roots, colon-separated (with it the file's `[[spaces]]` are left out whole) |
| `BATON_SPACES` | the roots' names, colon-separated |
| `BATON_NOTES` | each root's notes vault, colon-separated by position (an empty entry: that root keeps its notes; ADR 0007) |
| `BATON_EFFECTS` | tests: file the effects are appended to, besides being run |
| `BATON_EFFECTS_ONLY` | tests: `1` records the effects without running them |
| `BATON_PROG` | the program name in messages (`task` when run as the `task` link) |
| `BATON_QUIET` | `1`: one status line on stderr, warnings first (or the error); set by the screens for the actions they run, dropped from what the command starts |
| `BATON_LOG_KEEP` / `TASK_LOG_KEEP` | Log entries a note keeps (default 8) |
| `TASK_MD_MAX_KB` / `EPIC_MD_MAX_KB` | note size limits for `lint` (12 / 10) |
| `TASK_STAGE_BY` | who a stage move is recorded as (default `user`) |
| `BATON_MUX` | `herdr` (default), `tmux` or `none` (no multiplexer: baton prints the agents' commands; ADR 0009) |
| `BATON_TMUX_SOCKET` | the tmux server: a socket name (`tmux -L`) or a path (`-S`); default tmux's own |
| `BATON_STATE_DIR` | the agents' registry folder's parent (default `${XDG_STATE_HOME:-~/.local/state}/baton`) |
| `TASK_BRIEF_<role>` | what the role has besides the generic tools, appended to its briefing (`[roles.<role>] brief`) |
| `HERDR_BIN_PATH` | the herdr binary (default `herdr` on `PATH`) |
| `BATON_BIN` | the baton the hooks of `.claude/settings.json` run (default `baton` on `PATH`) |
| `TASK_CYCLE` | `0` keeps the cycle and map panels closed (config `panels`, default true) |
| `TASK_WATCH_INTERVAL` / `TASK_WATCH_SYNC_EVERY` / `TASK_AUTOPARK_EVERY` / `TASK_PR_CACHE_TTL` | watch timings in seconds (60 / 900 / 900 / 300); `baton watch install` puts them in the launchd agent (systemd unit) when set |
| `BATON_WATCH_SERVICE` | what `baton watch install` writes: `launchd` (default on macOS) or `systemd` (elsewhere: a `systemd --user` unit) |
| `BATON_SYSTEMD_USER` | the systemd user unit folder (default `${XDG_CONFIG_HOME:-~/.config}/systemd/user`) |
