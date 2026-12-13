//go:build !unix

package agentstate

// processAlive cannot tell off Unix: the process counts as running.
func processAlive(int) bool { return true }
