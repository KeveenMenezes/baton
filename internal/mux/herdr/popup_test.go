package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// ClosePopup sends popup.close on the socket and reads the answer; an error answer is an error.
func TestClosePopup(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "hp") // short: a unix socket path has a length limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	got := make(chan string, 2)
	answers := []string{`{"id":"baton-popup","result":{}}`, `{"id":"baton-popup","error":{"code":"x","message":"no popup"}}`}
	go func() {
		for _, a := range answers {
			c, err := l.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var req struct{ Method string }
			_ = json.Unmarshal(line, &req)
			got <- req.Method
			_, _ = c.Write([]byte(a + "\n"))
			_ = c.Close()
		}
	}()
	m := Mux{Socket: sock}
	if err := m.ClosePopup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if mth := <-got; mth != "popup.close" {
		t.Errorf("method %q", mth)
	}
	if err := m.ClosePopup(context.Background()); err == nil || err.Error() != "herdr popup.close: no popup" {
		t.Errorf("error answer: %v", err)
	}
	if err := (Mux{Socket: filepath.Join(dir, "none")}).ClosePopup(context.Background()); err == nil {
		t.Error("no socket: no error")
	}
}
