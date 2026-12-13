// Package memory keeps a task's or an epic's note small: the "## Log" section holds the newest entries and older
// ones move, in order, to a log file next to it; a size check warns before the note gets too big for an agent's
// context. Text in, text out: the store does the file I/O and the locking.
//
// To port: dotfiles task/memory.py (log, rotate, lint).
package memory
