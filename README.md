# baton

**Pass the baton between AI agents.** baton runs your work as epics and tasks, each task carried by role agents
through **build → check → ship**: the implementer plans and builds, a fresh reviewer and then the tester check,
and you decide at two gates only (the plan and the ship). The mechanical work (logs, state, syncs, PR
follow-ups, "an agent is waiting on you" notifications) is baton's, so agents spend their calls on judgment.

> Status: early. The design comes from a bash tool used daily; it is being ported here command by command
> ([roadmap](docs/roadmap.md)). Only `baton step` and `baton version` exist today.

## Ideas
- **Notes are the memory.** Each task is a Markdown note (an Obsidian vault works) that survives context
  compaction; code lives in git worktrees apart from the notes.
- **Gates, not babysitting.** You approve the plan and the ship; everything between runs on its own.
- **Any terminal.** herdr, tmux, or none (baton prints the command). Claude Code first; other runtimes are adapters.

## Build
```sh
make build && ./bin/baton help
```

## Contributing (people and agents)
Start with [AGENTS.md](AGENTS.md), then [docs/architecture.md](docs/architecture.md). `make check` must be green.

## License
[MIT](LICENSE)
