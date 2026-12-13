#!/bin/sh
# The clean account's run (test/linux-clean/Dockerfile): a local epic and two local tasks, each through
# build → check → ship with the role agents, t1 on tmux and t2 on mux none. The claude is the e2e's fake one
# (FAKE_CLAUDE_ACT=1: it runs the role's `baton` calls); a real claude with a mounted login takes its place on PATH.
# Exit 0 when every check passes. Roteiro: docs/linux-clean.md.
set -u
PASS=0 FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ✓ $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  ✗ $1"; }
check() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }
die() { echo "✗ $*"; exit 1; }

R=$HOME/tasks V=$HOME/notes
export FAKE_CLAUDE_ACT=1 FAKE_CLAUDE_LOG=$HOME/claude.log TZ=UTC
git config --global user.name dev && git config --global user.email dev@example.invalid
git config --global init.defaultBranch main

echo "baton $(baton version) · $(tmux -V) · $(git --version) · $(uname -sm)"
echo "config"
baton config init >/dev/null || die "config init"
cat >"$HOME/.config/baton/config.toml" <<EOF
[[spaces]]
name = "work"
root = "$R"
notes = "$V"
repos = "$HOME/projects"
tracker = "none"
EOF
check "config check" 'baton config check >/dev/null'

# The epic and the tasks are written by hand: \`baton epic new\` and \`baton new\` come with the Go lifecycle (5a).
echo "a local epic, two local tasks"
mkdir -p "$V/epics/e1" "$HOME/projects"
cat >"$V/epics/e1/e1.md" <<'EOF'
---
source: local
ref: "-"
short: E1
title: "Clean account"
status: active
created: 2026-12-13
---
# E1 · Clean account

## Goal
The cycle on a clean Linux account.

## Shared decisions
- none

## Log
EOF
task_new() { # <id> <title>
    mkdir -p "$V/tasks/$1" "$R/$1/repo"
    git -C "$R/$1/repo" init -q && git -C "$R/$1/repo" commit -q --allow-empty -m init &&
        git -C "$R/$1/repo" checkout -q -b "feature/$1"
    cat >"$V/tasks/$1/$1.md" <<EOF
---
ticket:
title: "$2"
stage: ""
epic: "[[e1]]"
created: 2026-12-13
tags: [task]
---
# $1

## Context
$2.

## Decisions

## Next step
Write the code.

## Log
- 2026-12-13 10:00 task created
EOF
}
task_new t1 "Cycle on tmux"
task_new t2 "Cycle on none"
check "status lists both tasks under the epic" 'baton status e1 | grep -q t1 && baton status e1 | grep -q t2'

stage() { baton stage "$1" --json; }
wait_for() { # <task> <what> <grep -E pattern on stage --json>
    i=0
    while ! stage "$1" | tr -d ' \n' | grep -Eq "$3"; do
        i=$((i + 1))
        [ $i -gt 300 ] && { bad "$1: $2 (timed out)"; stage "$1"; tail -20 "$FAKE_CLAUDE_LOG"; return 1; }
        sleep 0.3
    done
    ok "$1: $2"
}

echo "t1 on tmux"
export BATON_MUX=tmux BATON_TMUX_SOCKET=clean
tm() { tmux -L clean "$@"; }
# a plain sh in the panes: the role agents' commands run in them
tm new-session -d -s t1 -x 200 -y 50 -c "$R/t1/repo" /bin/sh \; set-option -g default-command /bin/sh \; \
    set-option -t t1 @baton_label t1
cd "$R/t1/repo" || die "cd t1"
baton stage . build >/dev/null 2>&1
wait_for t1 "the implementer planned (gate 1)" '"kind":"plan"'
baton approve . >/dev/null 2>&1
wait_for t1 "built, reviewed, tested: the ship waits for the user" '"stage":"check".*"next":"ship"'
baton stage . ship >/dev/null 2>&1
check "t1 is in ship" 'stage t1 | tr -d " \n" | grep -q "\"stage\":\"ship\""'
check "t1: the tester passed its criterion" 'baton accept t1 list | grep -q "pass"'
check "t1: the implementer ran in the task's session" 'grep -q "^tt1-impl start" "$FAKE_CLAUDE_LOG"'
check "t1: the reviewer and the tester ran" 'grep -q "^tt1-rev start" "$FAKE_CLAUDE_LOG" && grep -q "^tt1-test start" "$FAKE_CLAUDE_LOG"'
check "t1: the implementer's pane stays, the checkers' are parked" \
    'tm list-panes -s -t t1 -F "#{@baton_agent}" | grep -q tt1-impl && ! tm list-panes -s -t t1 -F "#{@baton_agent}" | grep -q tt1-rev'
check "t1: list shows the implementer from the hooks' registry" 'baton list --json | grep -q "\"implementer\": \"idle\""'
tm kill-server

echo "t2 on none"
export BATON_MUX=none
cd "$R/t2/repo" || die "cd t2"
# mux none prints, on stderr, the command that starts each role and its briefing: run it, paste the briefing
start_printed() {
    awk '/^# start /{getline; print; exit}' "$1" >"$HOME/cmd"
    awk '/^# paste into /{getline; print; exit}' "$1" >"$HOME/brief"
    [ -s "$HOME/cmd" ] || return 1
    sh -c "$(cat "$HOME/cmd")" <"$HOME/brief" >/dev/null 2>&1
}
baton stage . build 2>"$HOME/err" >/dev/null
check "t2: stage build printed the implementer's command" 'start_printed "$HOME/err"'
check "t2: the plan waits for the user" 'stage t2 | tr -d " \n" | grep -q "\"kind\":\"plan\""'
baton approve . 2>"$HOME/err" >/dev/null
check "t2: approve printed the implementer's command" 'start_printed "$HOME/err"'
check "t2: in check, the review" 'stage t2 | tr -d " \n" | grep -q "\"stage\":\"check\""'
for role in tt2-rev:check tt2-test:test; do
    who=${role%%:*} part=${role#*:}
    baton __briefing t2 "$part" | BATON_AGENT=$who claude --session-id "$who-t2" >/dev/null 2>&1
done
check "t2: the ship waits for the user" 'stage t2 | tr -d " \n" | grep -q "\"next\":\"ship\""'
baton stage . ship >/dev/null 2>&1
check "t2 is in ship" 'stage t2 | tr -d " \n" | grep -q "\"stage\":\"ship\""'

echo "the views"
check "status" 'baton status e1 | grep -q ship'
check "summary" 'baton summary --line t1 | grep -q ship'
check "stats" 'baton stats >/dev/null'
check "the notes stay in the vault, the code folders hold no note" '[ -f "$V/tasks/t1/t1.md" ] && [ ! -e "$R/t1/TASK.md" ]'
check "nothing of the bash task on this account" '! command -v task >/dev/null && [ ! -e "$HOME/dotfiles" ]'

echo "── $PASS ok, $FAIL failed"
[ "$FAIL" -eq 0 ]
