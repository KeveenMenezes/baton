# 0012 — The bash task is retired: `task` is a link to baton, config.toml is the only config

- Status: accepted
- Date: 2026-12-13

## Context
After Phase 5a (ADR 0011) baton held the cycle, the notes, the screens and the life cycle, but the bash `task` was
still installed and still called: the dotfiles' integrations (herdr's keys and plugin, gh-dash, nvim, the launchd
agent, `pr-view`, `chrome-open`) ran it, the settings' hooks fell back to its `.sh`, `TASK_BATON=0` and
`TASK_BATON_EFFECTS=bash` sent work back to it, and a few things existed only there: the epic's controller agent,
`visual sync`, the CLAUDE.md part of `task hooks`, the map pane of `map add-node` (left in the effects file for the
bash to run), `epic pick`, `board --restart`. The settings lived in the bash's `config.sh`, which baton read only
through the environment the bash passed it. Agents of other epics, and the user's habits, call `task <command>`
with the bash's names (`task log`, `task st`, `task hooks`, `task review` …). Two ways of doing one thing meant two
places to fix.

## Decision
- **The bash is deleted from the dotfiles** (`bin/task`, `task/*.sh`, `task/*.py`, its tests, launchd plist); the
  strangler of ADR 0001 is finished. The dotfiles' `install.sh` links `task` → `baton`, runs `baton watch install`
  and `baton doctor hooks --apply`.
- **`task` is a name of baton, not a wrapper.** Run as `task`, baton says `task` in its messages (`BATON_PROG`, set
  by `cmd/baton` from argv[0]). The bash's names that baton spells differently stay as aliases
  (`internal/cli/legacy.go`: `ls`, `st`, `hooks`, `compact-memory`, `migrate-stage`, `review`, `new-from-issue`,
  `new-from-item`, `new-wizard`, …), checked against `task stats` (the calls by subcommand) before the bash went.
  A command with no baton counterpart is **retired**: it says why and what to use instead of "unknown command"
  (`migrate`, `migrate-stage --to-3|--lang-en|--unset-inferred`, `epic pick` and `board --restart`, both replaced by
  the hub). `cycle --key|--tick`, which only the bash panel called, are gone with it.
- **What only the bash did moves into baton**: `visual sync` and `visual report` (the workspaces renamed and moved
  into their epic's group through the mux port), the epic's controller (`screen.Service.Controller`, from
  `epic open --agent` and `agent <epic> controller`), the CLAUDE.md of each task and epic in `doctor hooks`, the
  map pane of `map add-node` (run as an effect), the popup closing itself.
- **The effects run here or warn.** `screen` runs every effect a move returns; one it cannot run is a warning on
  stderr, not a line in a file. `BATON_EFFECTS` (append a copy) and `BATON_EFFECTS_ONLY=1` (record, do not run)
  are for tests; `TASK_BATON_EFFECTS` and `TASK_BIN` are gone.
- **`config.toml` is the only config.** The dotfiles version their `baton/config.toml` (spaces with roots, notes and
  trackers, roles, preflight); nothing reads `~/.config/task/config.sh`. Scripts read settings through
  `baton config spaces --json` (`baton config show` says where each value comes from). The environment still wins, setting by setting
  (ADR 0006), for tests and one-off runs; the `TASK_*` names stay as aliases of the settings they named.
- **The hooks run baton only**: `"${BATON_BIN:-baton}" hook <event>`, no `.sh` fallback.
- **The parity with the bash becomes goldens** recorded from it before it went (`internal/e2e/testdata/bash/`);
  a known difference is listed with its reason. "Ported from …" comments stay as provenance: the source is in the
  dotfiles' history.

## Consequences
- One implementation: a fix is made once, and tmux, none and Linux get everything herdr had.
- A machine needs the baton binary for every command and hook; without it the agents' hooks fail (they exit 0, so a
  session still starts) and `task` is not found. `install.sh` installs it (`go install`, or the Homebrew cask)
  and warns when it cannot.
- The old names are a contract with agents and scripts written elsewhere: removing an alias needs the same check
  with `task stats` first.
- A folder the bash wrote still reads: the store keeps the bash's layout, locks and formats (ADR 0004).
- ADRs 0001, 0004, 0005, 0006, 0010 and 0011 describe the bash as alive; their decisions stand, the parts about the
  bash are history.
