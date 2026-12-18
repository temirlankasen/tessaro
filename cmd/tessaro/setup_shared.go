package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/temirlankasen/tessaro/internal/adapters/codex"
	"github.com/temirlankasen/tessaro/internal/localipc"
)

// Only an absent endpoint permits start. An unsafe, stale or unresponsive
// socket must never trigger a replacement or an implicit thread change.
func probeSharedCodex(ctx context.Context) (bool, error) {
	path, err := codex.DefaultSocketPath()
	if err != nil {
		return false, err
	}
	if _, err = os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	t, err := codex.Open(ctx, path)
	if err != nil {
		return false, err
	}
	return true, t.Close()
}

func ensureSharedCodex(ctx context.Context, invoke setupInvoke, probe func(context.Context) (bool, error)) error {
	problem := localipc.Explain("adapter_unavailable", "needs_rebind", "Could not verify the private shared Codex app-server. Inspect its local socket and version before binding a thread.")
	ready, err := probe(ctx)
	if err != nil || ctx.Err() != nil {
		return problem
	}
	if ready {
		return nil
	}
	if invoke(ctx, "codex", []string{"app-server", "daemon", "start"}, io.Discard) != nil {
		return problem
	}
	if ready, err = probe(ctx); err != nil || !ready {
		return problem
	}
	return nil
}
