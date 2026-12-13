# baton

**Pass the baton between AI agents.** baton runs your work as epics and tasks, each task carried by role agents
through **build → check → ship**: the implementer plans and builds, a fresh reviewer and then the tester check,
and you decide at two gates only (the plan and the ship). The mechanical work (logs, state, syncs, PR
follow-ups, "an agent is waiting on you" notifications) is baton's, so agents spend their calls on judgment.

> Status: early. The design comes from a bash tool used daily; it is being ported here command by command
> ([roadmap](docs/roadmap.md)). Today baton holds the task data and the cycle (`log`, `lint`, `rotate`, `next`,
> `summary`, `accept`, `finding`, `stage`, `ready`, `approve`, `map`), the reads (`status`, `list`, `map render`,
> `stats`) and the trackers (`tracker`: GitHub and Azure Boards) on the bash tool's folder layout, and the bash tool
> calls it for those commands. baton runs the cycle's screen work itself (stage labels, notifications,
> role agents parked, started and briefed, the tester's preflight) on herdr, tmux or none, and the task's life on
> screen (`open`, `park`, `autopark`, `agent`, `panels`, `bg`, `run-tab`, `doctor relayout`;
> [ADR 0011](docs/adr/0011-life-cycle-in-go.md)); the live screens are Bubble Tea (`board`, `hub`, `cycle --watch`).
> `baton watch` is the daemon (`baton watch install`: a launchd agent on macOS, a `systemd --user` unit on Linux).
> `baton help` lists the commands in three blocks: yours, the agents', maintenance.

## Without herdr
- **tmux:** `mux = "tmux"` in config.toml (`tmux_socket` for another server). A tmux session is a workspace (its
  epic's group in the `@baton_group` option), a window a tab; baton opens and parks tasks, labels them, starts and
  briefs the agents and notifies (tmux and the desktop).
- **none:** `mux = "none"`: baton prints the agent's command and briefing for you to run in any terminal; `park`
  and the tabs need a multiplexer (they say so).
- **The agents' state** comes from Claude Code's hooks: add `baton hook agent-state` to every event of the
  project's `.claude/settings.json` (SessionStart, UserPromptSubmit, PreToolUse, PermissionRequest, PostToolUse,
  Notification, Stop, SessionEnd), and `baton status`/`list`/`watch` show each agent working, idle or blocked
  ([ADR 0009](docs/adr/0009-tmux-none-registry-preflight.md)).

## Ideas
- **Notes are the memory.** Each task is a Markdown note (an Obsidian vault works) that survives context
  compaction; code lives in git worktrees apart from the notes.
- **Gates, not babysitting.** You approve the plan and the ship; everything between runs on its own.
- **Any terminal.** herdr, tmux, or none (baton prints the command). Claude Code first; other runtimes are adapters.

## Install
```sh
go install github.com/KeveenMenezes/baton/cmd/baton@latest   # Go 1.26+; or: make build && ./bin/baton help
brew install --cask keveenmenezes/tap/baton                   # macOS, from the releases
```
Each tag `v*` publishes a GitHub release with `baton_<version>_<os>_<arch>.tar.gz` for darwin and linux, amd64 and
arm64 (`.goreleaser.yaml`, `.github/workflows/release.yml`), and the cask in `KeveenMenezes/homebrew-tap`, pushed
with a deploy key that can write only to the tap (secret `HOMEBREW_TAP_DEPLOY_KEY`). The
binary is not notarized: the cask drops the quarantine flag after install. Locally, `make release-check` validates
the config and `make snapshot` builds the release into `dist/` without publishing.
## Config
`~/.config/baton/config.toml` (`$XDG_CONFIG_HOME/baton/`, or the file `BATON_CONFIG` names) holds the spaces (where
tasks live: root, repos, tracker, accounts), the multiplexer, the roles' models, the notes' limits and the watch
timings, the checks to run before the tester and what a role has besides the generic tools:
```sh
baton config init    # a commented template
baton config check   # validate it (an invalid file stops every command)
baton config show    # the values in use and where each came from: env, file or default
```
A space's `notes` key names an Obsidian vault for its notes (`tasks/<id>/<id>.md`, `epics/<id>/<id>.md`); the code
stays in `root`, one folder per task. `baton doctor migrate --all` (a dry run; `--apply` to move) brings older tasks
over ([ADR 0007](docs/adr/0007-notes-move-out-code-stays.md)). A task's `stage:` lives in its note's front matter,
the fields Obsidian queries (`stage`, `epic`, `repos`, `prs`, `parked`, `closed`) are written only by baton, and
`baton doctor vault --apply` writes the vault's Bases views (`bases/tasks.base`); an epic's note shows its tasks in
an embedded view ([ADR 0008](docs/adr/0008-front-matter-is-the-query-surface.md)).
The roles and templates ship inside the binary; `~/.config/baton/roles/<name>.md` (or `templates/<name>`) replaces
one, `<name>.local.md` adds to it, and `baton doctor roles` shows where each comes from. Every task's
`.claude/settings.json` runs `baton hook session-start|post-tool|stop|agent-state` (`baton doctor hooks --apply`
brings them all to the current template).
An environment variable still wins over the file: the bash `task` passes its roots as `BATON_ROOTS` (colon-separated
folders holding `<id>/` and `_epics/<id>/`), its vaults as `BATON_NOTES` and its other values; the variables are in
[docs/architecture.md](docs/architecture.md#the-seam-with-the-bash-task-fase-2), the decision in
[ADR 0006](docs/adr/0006-config-file.md). Without a file and without `BATON_ROOTS`: `~/baton/notes`.
Paths take `~` and `$VARS` and must come out absolute (an unset variable is an error).
```toml
[[preflight]]            # baton preflight <task>: before the tester starts; GitHub is always checked
name = "VPN"
command = "nc -z -w 2 10.0.0.1 443"   # run with sh -c; exit 0 = ok
message = "VPN off"
spaces = ["work"]        # only for these spaces (default: all)

[roles.tester]
brief = "Also the read-only SQL client `mysql-ro`."
```

## Contributing (people and agents)
Start with [AGENTS.md](AGENTS.md), then [docs/architecture.md](docs/architecture.md). `make check` must be green.

## License
[MIT](LICENSE)
