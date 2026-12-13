// Package store reads and writes the notes folder as the bash task lays it out today: the task and epic notes
// (TASK.md, EPIC.md, LOG.md) and the cycle files in <task>/.task/ (state, acceptance, review, map, pr).
// It is the only package that touches the notes folder; everything above it works with model and cycle types.
//
// While the bash task still writes the same files (the strangler, ADR 0004), the store takes the bash locks
// (flock(2) on "<file>.lock" for a cycle file, on the note itself for a note), writes the cycle files in jq's
// format (map.json in Python's, the same bytes), and keeps every key it does not know, where it was.
package store
