// Package memory keeps a task's or an epic's note small: the "## Log" section holds the newest entries and older
// ones move, in order, to a log file next to it; a size check warns before the note gets too big for an agent's
// context; the generated block under "## Next step" is replaced in place. Text in, text out: the store does the
// file I/O and the locking.
//
// Ported from dotfiles task/memory.py (log, rotate, next, lint): the same bytes out for the same bytes in.
package memory
