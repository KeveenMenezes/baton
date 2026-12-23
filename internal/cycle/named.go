package cycle

import "regexp"

var taskCmd = regexp.MustCompile(`\btask (accept|agent|finding|list|log|map|open|park|pr-body|preflight|ready|review-finding|stage)\b`)

// Named puts the command's name (prog, "": baton) in one of our fixed texts, which say `task <command>`: the program
// also runs as the link task, and a message must name the command the reader has.
func Named(text, prog string) string { return taskCmd.ReplaceAllString(text, progOr(prog)+" $1") }
