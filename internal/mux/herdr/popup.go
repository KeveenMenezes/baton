package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// ClosePopup implements mux.Popups: herdr's popup.close over its API socket (the CLI has no command for it).
// Ported from popup_close (dotfiles bin/task), which sent it through the workflow plugin's hlib.
func (m Mux) ClosePopup(ctx context.Context) error {
	if m.Socket == "" {
		return errors.New("herdr: no API socket")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", m.Socket)
	if err != nil {
		return fmt.Errorf("herdr popup.close: %w", err)
	}
	defer func() { _ = c.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	req, _ := json.Marshal(map[string]any{"id": "baton-popup", "method": "popup.close", "params": map[string]any{}})
	if _, err := c.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("herdr popup.close: %w", err)
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil // herdr killed the popup, and maybe the answer with it: closed is what was asked
	}
	var resp struct {
		Error *struct{ Message string } `json:"error"`
	}
	if json.Unmarshal(line, &resp) == nil && resp.Error != nil {
		return fmt.Errorf("herdr popup.close: %s", resp.Error.Message)
	}
	return nil
}
