//go:build unix

package agentstate

import (
	"errors"
	"syscall"
)

// processAlive: signal 0 reaches the process (EPERM: it runs, as another user).
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
