package main

import (
	"context"
	"errors"
	"os"

	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
)

// Discovery does not create keys or start an unrelated agent profile.
// Only a real tool call can launch the owner's initialized Desktop mailbox.
func ensureDesktop(ctx context.Context) (string, error) {
	c := newConnector()
	cfg, err := c.readConfig()
	if errors.Is(err, os.ErrNotExist) {
		return "", localipc.Explain("unbound", "unbound", "Initialize the Desktop mailbox with tessaro init --desktop --file-permissions.")
	}
	if err != nil {
		return "", err
	}
	if cfg.Relay != daemon.MailboxProfile {
		return "", localipc.NewError("binding_mismatch", "needs_rebind")
	}
	c.pinProfile(cfg)
	status, err := c.status(ctx)
	if err != nil && (errorCode(err) == "unavailable" || errorCode(err) == "runtime_unavailable") {
		if err = c.startSelectedDaemon(ctx, true, daemon.ProfileID(cfg.StateDir, cfg.Relay)); err != nil {
			return "", err
		}
		status, err = c.status(ctx)
	}
	if err != nil {
		return "", err
	}
	id := daemon.ProfileID(cfg.StateDir, cfg.Relay)
	if status.ProfileID != id || status.Session != daemon.DesktopSession || status.Binding != "desktop_mailbox" {
		return "", localipc.NewError("binding_mismatch", "needs_rebind")
	}
	return id, nil
}
