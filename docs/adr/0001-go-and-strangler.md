# 0001 — Go, and a strangler migration from the bash tool

- Status: accepted; the strangler finished in 0012 (the bash retired)
- Date: 2026-12-12

## Context
The bash `task` grew to ~45 commands and ~7.5k lines (bash, Python, jq, awk, perl), macOS-only, with Markdown
parsed in many places and three locking schemes. Agents call it hundreds of times a day.

## Decision
Rewrite in Go in its own repository. Commands move one by one; the bash tool delegates moved commands to baton,
and its end-to-end test stays the acceptance test until the Go one replaces it.

## Consequences
One static binary, fast start-up, native YAML/JSON/locks, cross-platform, Bubble Tea for the TUI. Two code bases
for a while: a moved command is removed from bash in the same change that delegates it.
