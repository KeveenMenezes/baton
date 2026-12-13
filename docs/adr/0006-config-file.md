# 0006 — config.toml: spaces in a file, the environment still wins

- Status: accepted; config.toml the only config since 0012 (the bash and its config.sh retired)
- Date: 2026-12-13

## Context
Until Fase 4b baton took every setting from the environment: the roots (`BATON_ROOTS`), the accounts and the
tracker (`TASK_WORK_GH_ORGS`, `TASK_PERSONAL_REPOS_DIR`, `TASK_ADO_*`), the roles' models, limits and watch timings
(`TASK_*`). The bash `task` sets them from `~/.config/task/config.sh`; without it baton only knew `~/baton/notes`.
To run on its own (Fase 5 retires the bash) baton needs its own configuration, while the bash keeps calling it with
the environment it builds today.

## Decision
- **One file:** `~/.config/baton/config.toml` (`$XDG_CONFIG_HOME/baton/config.toml`; `BATON_CONFIG` names another),
  read in `internal/config` with `github.com/BurntSushi/toml`: the first dependency outside `golang.org/x`, chosen
  over a hand-written parser because a config error must point at the right line, and the library is small, stable
  and has no dependencies of its own.
- **Contents:** `[[spaces]]` (name, root, repos, tracker = github | azure | none, branch_prefix, gh_orgs,
  `azure = {org, project}`), `mux`, `runtime`, `claude_dirs`, `notify`, `visual`, `[limits]`, `[roles.<role>]`
  (model, effort, window_1m), `[watch]`. Paths take `~` and `$VARS` and must come out absolute: a relative root would follow the cwd and an unset variable would shorten it (`$UNSET/tasks` → `/tasks`), so both are errors. `baton config init` writes a commented
  template; `baton config show` prints each value with where it came from.
- **Precedence per setting: environment > file > default.** The bash keeps passing its values, so the file changes
  nothing for `task`. The spaces are all or nothing: with `BATON_ROOTS` the file's spaces, and the accounts that
  come from them (gh_orgs, repos, azure), are left out, so roots from one place never mix with accounts from another.
- **The account routing stays the bash's:** the first space is the work one (its gh_orgs are the work account's),
  the second space's repos folder is the personal account's, and one space at most uses Azure Boards. Per-space
  trackers and accounts are a later change.
- **Strict:** an unknown key or an invalid value (mux, runtime, tracker, role, a negative number, a space without
  root, a repeated name or root, Azure without org and project) is an error naming the file, and every command
  fails with it. A missing file is the default (one space under `~/baton`).

## Consequences
- baton runs without the bash: `baton config init`, edit the spaces, done.
- A broken file stops every baton command, since falling back to the defaults would send the notes to other roots.
  `baton config check` shows the error, at the file and the line of its key (`config.toml:7: preflight[0] (VPN):
  command is required`). The Claude hooks run baton with stderr discarded (a hook must not get in
  the agent's way), so their Log lines (push, green tests, PR) are lost while the file is broken; the Stop hook
  checks the file and tells the agent once, which is where it surfaces.
- `mux = "tmux"` was refused until the tmux adapter existed, so the file never promised what baton did not run;
  since Fase 4c `tmux` and `none` are accepted (ADR 0009), with `tmux_socket`, `[[preflight]]` and `[roles.<role>] brief`.
- `baton watch install` writes `BATON_ROOTS` into the launchd agent only when the environment gave the roots; with
  the spaces in the file it passes `BATON_CONFIG` / `XDG_CONFIG_HOME`, and the daemon reads the same file (its
  `[watch]` timings included). The timings set in `config.sh` (`TASK_WATCH_INTERVAL`, `TASK_WATCH_SYNC_EVERY`,
  `TASK_AUTOPARK_EVERY`, `TASK_PR_CACHE_TTL`) go into the agent when set: the daemon does not source `config.sh`.
- Two sources while the bash lives: a value in both `config.sh` and `config.toml` takes the `config.sh` one when
  `task` calls; `baton config show` says which. Retiring `config.sh` is Fase 5.
- A new key needs the struct, the validation, `Settings()` and the template; the strict decode catches typos.
