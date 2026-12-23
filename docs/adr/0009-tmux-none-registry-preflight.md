# 0009 — tmux and none, the agents' registry from hooks, the preflight in config.toml

- Status: accepted
- Date: 2026-12-13

## Context
Through Fase 4b baton ran the cycle's screen work only on herdr (ADR 0005): herdr knows which pane runs an agent
and whether that agent is working, idle or waiting on the user. tmux and a plain terminal know neither. The
preflight before the tester (a VPN, a DB tunnel) and the tester's own tools (a read-only SQL client) were one
company's values written in the bash and in baton's briefing. `baton watch install` wrote only a launchd agent. To
run on a clean Linux account with baton, tmux and Claude, all three had to change.

## Decision
- **The agents' registry (`internal/agentstate`)**, fed by Claude Code's hooks: `baton hook agent-state` reads the
  hook's JSON on stdin and writes one file per session under `$BATON_STATE_DIR/agents`, or
  `$XDG_STATE_HOME/baton/agents` (default `~/.local/state/baton/agents`), atomically: session id, `BATON_AGENT`
  (the agent's name), cwd, the tmux server and pane (`$TMUX`, `$TMUX_PANE`), status and time. The status is a pure
  function of the event: SessionStart and Stop → idle; UserPromptSubmit, PreToolUse and PostToolUse → working;
  PermissionRequest and a permission or idle Notification → blocked; SessionEnd removes the file. SessionStart
  also drops the entries of sessions that ended without it: in tmux those whose server is gone (a live server's
  panes are the tmux adapter's to check), elsewhere those not updated for 7 days. An entry is never dropped for
  its age alone in tmux: an agent may wait on the user for days. The hook always exits 0: it must never stop the agent. The task's
  `settings.json` (dotfiles `task/templates/settings.json`) runs it on every event (`task/hooks/agent-state.sh`).
- **mux/tmux:** a session is a workspace (`@baton_label`, `@baton_group`), a window a tab, a pane a pane
  (`@baton_pane`); the agent's name goes in the pane's `@baton_agent`; tokens in the session's
  `@baton_<source>_<key>`. One `list-panes -a -F` reads everything, its fields parted by `|~|` (tmux before 3.4
  prints a tab as `_`). A pane holds an agent while it does not run a shell and the registry has its server and
  pane, whatever the entry's age (an older session of the same pane is dropped); an agent started but not yet
  hooked is "unknown". StartAgent writes a POSIX start script (folder, `BATON_AGENT`, the runtime's arguments;
  it removes itself) and types only `sh <file>` with `send-keys`, which any shell runs alike, nu and fish
  included, and which hands the agent the shell's environment (direnv's too); a pane still loading its shell is
  `ErrShellLoading`. It then waits for the SessionStart hook; Prompt pastes a buffer and
  sends Enter. Notify is `display-message` and the desktop notifier (`internal/mux/desktop`: `osascript` on macOS,
  `notify-send` on Linux). `tmux_socket` (`BATON_TMUX_SOCKET`) picks the server (`-L`, or `-S` for a path).
  The task's session is the one named or labelled after it (`8880-migracao` → "8880 migracao"); creating it is
  still by hand or the bash: baton opens tasks on screen in Fase 5.
- **mux/none:** there is no screen: StartAgent and Prompt print the command and the briefing for the user to run;
  the command is one call of `sh -c` with the folder, `BATON_AGENT` and the arguments as its words, so it pastes
  into any shell;
  status, list and watch show the agents of the registry.
- **The preflight is config:** `[[preflight]]` in config.toml (name, command run with `sh -c`, message, spaces,
  timeout). `baton preflight <id|.>` runs them plus the one check every task needs (GitHub reachable from its first
  repository); the `start-tester` effect runs in Go: problems go to `env_blocked` and the Log ("blocked: env") and
  the tester waits; when everything passes it is briefed. What a role has besides the generic tools is
  `[roles.<role>] brief` (or `TASK_BRIEF_<role>`), appended to its briefing.
- **No company value in the code:** `internal/archtest/portable_test.go` fails on a string literal with `date -v`,
  `stat -f`, `scutil`, `/opt/homebrew` or a company's values, and on `launchctl`/`osascript` outside their adapter.
- **`baton watch install` on Linux** writes a `systemd --user` unit (`~/.config/systemd/user/<label>.service`,
  `Restart=on-failure`, the log in `$XDG_STATE_HOME/baton/watch.log`) and enables it; on macOS the launchd agent as
  before. `BATON_WATCH_SERVICE=launchd|systemd` overrides the choice. The service gets `XDG_STATE_HOME`,
  `BATON_STATE_DIR`, `BATON_MUX` and `BATON_TMUX_SOCKET` from the shell that installs it, so the daemon reads the
  registry the hooks write.

## Consequences
- baton's tmux and none run the cycle with no herdr: labels, notifications, the roles started and briefed, the
  tester's preflight. The state of an agent is only as fresh as its last hook; one that dies without SessionEnd
  stays until its pane is gone or back at its shell or its tmux server is gone (tmux), or 7 days (none). With none
  an agent that ended without SessionEnd shows as idle until then.
- With tmux or none every Claude session started from a task folder writes to the registry. With herdr, which does not
  read it, the hook is not installed (since 2026-12-22; it ran on every tool call for nothing): changing `mux` needs
  `baton doctor hooks --apply`.
- A machine's checks and tools live in the user's config.toml (the author's: the dotfiles' `baton/config.toml`),
  so the preflight of one company does not run elsewhere, and a new one needs no code.
- The CI runs on ubuntu and macOS with tmux installed: the tmux adapter's integration test drives a real server.
- Not here (Fase 5): opening, parking and closing tasks on screen in Go, the embedded roles and templates, the
  test on a clean Linux account, a release with binaries and a Homebrew tap.
