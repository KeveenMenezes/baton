# 0003 — Ports and adapters, pure core

- Status: accepted
- Date: 2026-12-12

## Context
The bash tool is tied to one multiplexer (herdr), one agent runtime and company-specific checks, which blocks
other users and makes tests slow (they need a real multiplexer and real agents).

## Decision
The core (`model`, `cycle`, `memory`) is pure. Multiplexer, tracker and agent runtime are ports with adapters
(herdr, tmux, none; GitHub, Azure; Claude Code). Company specifics are config. `internal/archtest` enforces the
dependency direction.

## Consequences
Most tests run in milliseconds with fakes; the multiplexer adapters get their own integration tests. A new
integration is a new adapter, not a change to the core.
