# 0011 — The task's life cycle in Go: the layout on the mux port, embedded roles and templates, hooks in the binary

- Status: accepted
- Date: 2026-12-13

## Context
Up to Phase 5b baton ran the cycle, the notes, the watch and the screens, but a task still came on screen, left it
and went away through the bash: `task_up`/`layout.sh` (where a task lives in herdr, the WIP limit, park and
autopark, the bg and run tabs, relayout), `cycle_exit` and the map pane (two effects baton handed back, ADR 0005),
`new`, `close`, `epic`, `pr`, `move`/`relink`. The roles, the templates and the Claude hooks were files of the
dotfiles checkout, so baton needed that checkout to start an agent or write a note. The screens of 5b (ADR 0010)
acted through the bash `task`. Phase 5c retires the bash; first everything it does has to exist in baton, on every
multiplexer, not only herdr.

## Decision
- **The layout is `internal/screen`, over the mux port.** The port gains the life-cycle calls (workspaces with
  groups, close and rename a tab or a workspace, move a pane, run a command, the foreground process); herdr maps them
  to its own calls, tmux to sessions (a group is the `@baton_group` option), none to `ErrNoScreen` (the command
  prints what to run). `screen` decides where a task lives (`Places`, the two layouts: a workspace per task in its
  epic's group, or tabs in the epic's workspace when the multiplexer has no groups), brings it up (`TaskUp`), parks
  it (a busy agent or a process outside the shell refuses, `--force` overrides), keeps the WIP count, opens a role
  (`Agent`), the cycle and map panels and the bg/run tabs, and plans and runs an epic's relayout
  (`doctor relayout <epic> [--apply]`, a dry run by default). It reads the notes through a `Desk` interface the cli
  implements, so it does not import `store`. No `internal/layout` package: one place decides where a task lives.
- **The effects `exit` and `map-pane` run in baton** (the `Desk` asks or closes, parks a paused task, opens the map
  pane); nothing a cycle move returns goes back to the bash any more unless `TASK_BATON_EFFECTS=bash`.
- **Commands one file each, ported with their cases** (`open`, `park`, `autopark`, `agent`, `bg`, `run-tab`,
  `panels`, `new` (an `owner/repo#n`, `AB#id` or PR URL; no argument: a wizard), `add-repo`, `close`, `path`,
  `epic list|open|sync|new|close|relayout`, `move`/`relink`, `pr sync|comments|drafts|body`, `pr-body`, `issue-new`,
  `tickets`, `handoff`, `capture`); the old names `new-wizard`, `new-from-issue`, `new-from-item` and `review` are
  hidden aliases (`__new-wizard`, …). Upstream they go through the ports: `vcs` (git worktrees) and `tracker`
  (issues, sub-issues, work items, reviews). `baton watch` calls the ported steps in-process (autopark, epic sync,
  the ship tick) instead of `task` subprocesses. The bash delegates each with `baton_on`
  (`TASK_BATON=0` keeps its own), as in every phase before.
- **The screens' actions run this binary for a ported command** (`goActions`, the `tui.Actions` adapter): each
  ported command registers its name (`portedHere`), and the cycle's own (stage, ready, approve, accept,
  review-finding) go here too, their effects on screen, unless `TASK_BATON_EFFECTS=bash` (only the bash's
  `baton_cmd` reads effects back). The rest (`cycle --key/--tick`, `edit`) still go to the bash `task`, and
  `TASK_BATON=0` sends all of them there; this replaces ADR 0010's "through the bash task until Phase 5a". The binary is `host.Self` (the tests leave it nil, so an action never re-runs the test binary).
- **Roles and templates are embedded** (`internal/assets`, `embed`), generic; a machine's own go in
  `~/.config/baton/{roles,templates}/`: `<name>.md` replaces, `<name>.local.md` is appended. Claude reads a role from
  a file, so the composed roles are written to `$XDG_STATE_HOME/baton/roles/` (atomic, only when one changed).
  `TASK_ROLES_DIR`, when set, still wins; the bash stops passing it by default. `baton doctor roles` shows the source
  of each.
- **The hooks are `baton hook session-start|post-tool|stop|agent-state`.** The settings template runs
  `sh -c 'b=${TASK_BATON_BIN:-baton}; [ "${TASK_BATON:-}" != 0 ] && command -v "$b" … && "$b" hook <event> || exec bash "$0"' '<the .sh>'`,
  so a machine without baton, one older than this, or a session with `TASK_BATON=0` keeps the bash hook until 5c
  (`TASK_BATON_BIN` names the binary, as for the commands). `baton doctor hooks [--apply]` rewrites every task's and
  epic's `.claude/settings.json` (a dry run by default); `new`, `add-repo` and `epic new` render the same template,
  so the two never differ.
- **Only the user closes a task.** `close` is a baton command now, so the folders' settings deny it:
  `Bash(task close:*)`, `Bash(baton close:*)` and the same two by the installed binary's absolute path (ADR 0013: the
  first version's `Bash(*task close*)` also denied every command that only mentioned it). A shell alias is not seen by
  the rules (an agent's shell does not load the user's aliases); the user's `! task close .` does not go through
  permissions.
- **Maintenance lives under `doctor`** (`hooks`, `roles`, `migrate`, `vault`, `relayout`, `compact-memory`,
  `migrate-stage`, `panels`); the bash's old names delegate to it.

## Consequences
- tmux and none get the whole life cycle, not only the cycle's effects; the fake mux tests both layouts, the WIP
  count, a refused park and the relayout plan without a terminal.
- A role or template change in the dotfiles no longer reaches baton by itself: it is an override file or a change
  here. The dotfiles copies stay for the bash path until 5c.
- The settings line depends on `sh` and `command -v`; a broken baton in PATH that exits non-zero falls back to the
  `.sh` too (it runs twice only if baton did its part and then failed).
- What stays bash until 5c: the controller's `agent` (`epic open --agent` opens the screen in baton, then starts it
  in the bash), `epic pick`, `migrate-stage --unset-inferred|--to-3` (baton reads the older stage names as they
  are), `board --restart`, `visual sync`, the CLAUDE.md part of `task hooks`, the e2e.
- `handoff` waits by polling the agent's status instead of `herdr --wait`, so it works on every multiplexer; the
  wizard of `new` and `issue-new` asks line by line (a number to pick) instead of fzf.
