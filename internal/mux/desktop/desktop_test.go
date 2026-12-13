package desktop

import "testing"

func TestAppleString(t *testing.T) {
	if s := appleString(`a "b" \c`); s != `"a \"b\" \\c"` {
		t.Errorf("appleString = %s", s)
	}
	if Notifier("plan9") != nil {
		t.Error("a notifier on plan9")
	}
}
