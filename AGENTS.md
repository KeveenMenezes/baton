# AGENTS.md — how to work in this repository

Instructions for coding agents (Claude Code, Codex, Cursor…) and for people. Read this first; the details are in
`docs/` (index: `llms.txt`).

## What baton is
A CLI that runs **epics** and **tasks** with AI **role agents**. A task goes **build → check → ship**: the
implementer plans and builds, a fresh reviewer and then the tester check, the user approves at two gates (the plan
and the ship). baton does the mechanical work (logs, state, syncs, notifications) so agents spend their calls on
judgment. Glossary: `docs/glossary.md`.

## Commands
- `make check` — format check, vet, tests (with the race detector) and lint. Run it before every commit.
- `make test` / `go test ./...` — tests only. `make build` → `bin/baton`.
- `go run ./cmd/baton help` — the CLI.

## Layout (rules enforced by `internal/archtest`)
```
cmd/baton           main: calls internal/cli only
internal/cli        commands, one file each, registered in init(); no I/O of its own besides out/err
internal/model      domain types; imports nothing of ours; pure
internal/cycle      the build → check → ship state machine; pure (reference package for conventions)
internal/memory     Log rotation and size limits of notes; pure (text in, text out)
internal/store      notes + state on disk, vault or old layout (port: store.Store); the only package that touches the notes
internal/tracker    upstream work items (port + adapters github/, azure/)
internal/mux        multiplexer (port + adapters herdr/, tmux/, none/, desktop/ notifications)
internal/agent      agent runtime (port + adapter claude/)
internal/screen     the task on screen (layout, park, WIP, relayout) and the cycle's effects (cycle + mux + agent)
internal/watch      baton watch: the daemon (adapters launchd/, systemd/)
internal/config     ~/.config/baton/config.toml
internal/agentstate the agents' registry, fed by Claude's hooks (mux tmux/none)
internal/preflight  the [[preflight]] checks of config.toml
internal/vcs        git worktrees for the life-cycle commands (port + adapter git/)
internal/assets     the embedded roles and templates, with overrides in ~/.config/baton/{roles,templates}/
internal/shellcmd   what an agent's shell command did (push, PR, green tests), for baton hook post-tool; pure
internal/tui        the live screens in Bubble Tea (board, cycle panel, map, hub); actions through the Actions port
```
Dependencies point inwards: `cli → store/tracker/mux/agent → cycle/memory → model`. A new package needs a rule in
`internal/archtest/arch_test.go` and a line in `docs/architecture.md`, or the tests fail.

## Conventions
- **Pure core.** `model`, `cycle`, `memory` take values and return values: no files, processes, network or clock
  (pass `time.Time` in). Side effects live in adapters behind an interface (a port).
- **Ports and adapters.** Code that calls an external tool (`gh`, `az`, `herdr`, `tmux`, `claude`, `git`) lives
  only in an adapter subpackage; the core depends on the interface. Every port has a fake for tests.
- **Tests.** Table-driven, next to the code (`x_test.go`). Behaviour ported from the bash `task` (retired, ADR 0012)
  cites its source (`// Ported from cycle_step_ok (dotfiles task/cycle.sh)`, in the dotfiles' history) and keeps its
  cases. Golden files in `testdata/`.
- **Errors.** Wrap with context (`fmt.Errorf("read %s: %w", path, err)`); no panics outside `init`.
- **Writes are safe.** Every write to a note or state file is atomic (temp file + rename) under the task's lock;
  a Log entry is never dropped.
- **Docs move with the code.** A behaviour change updates `docs/`; a decision that constrains future work gets an
  ADR in `docs/adr/` (next number, the template in `docs/adr/0000-template.md`).
- **Small changes.** One concern per commit, Conventional Commits (`feat(cycle): …`).
- **Portable.** macOS and Linux; no `date -v`, `stat -f`, `scutil`, hard-coded `/opt/homebrew`, or company-specific
  values in code (those are config); `launchctl`/`osascript` only in their adapters (`internal/archtest/portable_test.go`).

## Definition of done
`make check` green · tests for the new behaviour · docs/ADR updated · `baton help` shows any new command.

## Where to start a common change
- New command: `internal/cli/<name>.go` with `register(Command{…})` + a test in `internal/cli`.
- New stage rule: `internal/cycle` (table test first).
- New tracker / multiplexer: a subpackage implementing the port, plus its fake-backed tests.
- Renaming or retiring a command: keep the old name working in `internal/cli/legacy.go` (`legacy` maps it to the
  new one, `retired` says why it is gone): agents and scripts still call `task <old name>` (ADR 0012).
- A new command's place in `baton help`: `agentCmds`/`upkeepCmds` in `cli.go` (the rest are the user's).
