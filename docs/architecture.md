# Architecture

## Shape
Ports and adapters with a pure core. The CLI is a thin shell; the domain does not know which multiplexer,
tracker or agent runtime is in use.

```mermaid
flowchart LR
  cli[internal/cli] --> store & tracker & mux & agent & cycle & memory & config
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
| `internal/memory` | Log rotation, size limits | – | none |
| `internal/config` | config file | – | reads config |
| `internal/store` | notes + state | `model`, `cycle`, `memory`, `config` | notes folder |
| `internal/tracker[/…]` | GitHub, Azure Boards | `model`, `config` | network via adapters |
| `internal/mux[/…]` | herdr, tmux, none | `model`, `config` | processes via adapters |
| `internal/agent[/…]` | Claude Code | `model`, `config` | builds command lines |

The table is enforced by `internal/archtest`.

## Data on disk
Notes and code live apart (ADR 0002):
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
