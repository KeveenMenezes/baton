// Package stats is `stats`: token use per agent session, read from the agent runtime's transcripts, to check
// whether the epic/task model keeps contexts small, plus the task cycle's numbers and the agents' own calls of
// the task CLI. Ported from dotfiles task/stats.py; the JSON (`--json`, `--save`) and the text are the same.
//
// It reads the transcripts under <claude dir>/projects/*/*.jsonl (and their subagents/) and, read-only, the
// notes (TASK.md, EPIC.md, .task/state.json, .task/review.json) in each root's own directory order, as Python's
// glob does: the order decides ties and the order of a few JSON keys. It writes nothing: --save goes through
// the store.
package stats
