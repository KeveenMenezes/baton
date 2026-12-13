// Package store reads and writes the notes folder as the bash task laid it out: the task and epic notes
// (TASK.md, EPIC.md, LOG.md) and the cycle files in <task>/.task/ (state, acceptance, review, map, pr).
// It is the only package that touches the notes folder; everything above it works with model and cycle types.
//
// It takes the locks the bash task took (flock(2) on "<file>.lock" for a cycle file, on the note itself for a
// note), writes the cycle files in jq's format (map.json in Python's, the same bytes), and keeps every key it does
// not know, where it was: the files stay as they were while the bash wrote them too (ADR 0004; retired, ADR 0012).
package store
