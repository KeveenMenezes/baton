# The clean Linux account

baton has to run on an account that has only baton: no dotfiles, no bash `task`, no herdr, no company config.
`make linux-clean` checks that in a container (Docker or colima):

- **The image** (`test/linux-clean/Dockerfile`): `debian:stable-slim` with tmux, git and a user `dev` that has
  `/bin/sh` as its shell. The image holds two binaries, both cross-compiled on the host for the container's
  architecture:
  - `baton`;
  - `claude`, the fake one of the e2e (`internal/e2e/testdata/fakeclaude`). It fires the hooks a real session
    fires (`baton hook agent-state`) and, with `FAKE_CLAUDE_ACT=1`, makes the role's `baton` calls.
- **The run** (`test/linux-clean/run.sh`):
  1. `baton config init`, then a `config.toml` with one space: `root` and `notes` (a vault), tracker `none`.
  2. A local epic `e1` and two local tasks `t1` and `t2` in the vault, each with a git repository and no
     GitHub remote. The run writes these notes itself because `baton new` and `baton epic new` come with the
     Go lifecycle (phase 5a).
  3. **t1 on tmux**, in a tmux server of its own with a session labelled `t1`:
     - `baton stage . build`: the implementer starts in the session and writes the plan;
     - `baton approve .`: the implementer builds, the reviewer and then the tester run in their own windows and
       are parked when they finish, and the ship waits;
     - `baton stage . ship`.
  4. **t2 on mux none**:
     - baton prints each role's start command and briefing, and the script runs the command with the briefing
       on stdin, as a user would paste it;
     - the reviewer and the tester are started from `baton __briefing`;
     - the cycle ends in ship.
  5. The views: `status`, `summary` and `stats` run, the notes stay in the vault, and `task` is not on PATH.

```sh
make linux-clean          # builds test/linux-clean/bin/, the image baton-linux-clean, and runs it
```

The run exits 0 when every check passes and prints `── N ok, 0 failed`.

## With a real claude

The fake claude is the default because a real claude in the container needs a login. To use a real one, install
the Claude CLI in the image in place of `test/linux-clean/bin/claude`, mount a login (`-v
~/.claude:/home/dev/.claude:ro`, or `ANTHROPIC_API_KEY`), and leave `FAKE_CLAUDE_ACT` unset. The real agents then
do each role's work. That takes minutes per stage instead of seconds, so it is a manual check only.

## What it found

- **The GitHub preflight blocked a local task.** The check that runs before the tester asked GitHub about the
  task's repository even when that repository had no GitHub remote. A local task's tester then waited forever on
  "blocked: env". The check now runs only when a remote is on github.com (`preflight.OnGitHub`).
- **tmux panes and login shells.** A login shell reads `/etc/profile`, and on Debian that file resets PATH. The e2e
  tmux server and this run therefore use `default-command /bin/sh`. A user's own shell keeps its own PATH.
