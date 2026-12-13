package cli

import (
	"os"
	"testing"
)

// TestMain keeps the screens' actions off this binary: here it is the test binary, and an action that ran it
// ("autopark env") would run every test again, each one running it again. The fixture sets a script instead.
func TestMain(m *testing.M) {
	host.Self = nil
	os.Exit(m.Run())
}
