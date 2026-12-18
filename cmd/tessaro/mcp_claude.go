package main

import (
	"context"

	"github.com/temirlankasen/tessaro/internal/claudeipc"
	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/mcp"
)

func resolveClaudeMCPBinding(ctx context.Context, command cliCommand) (mcp.CurrentBinding, error) {
	client, err := daemon.SelectedClient()
	if err != nil {
		return mcp.CurrentBinding{}, err
	}
	evidence, err := claudeipc.ResolveCurrentEvidence(ctx, client)
	if err != nil {
		return mcp.CurrentBinding{}, err
	}
	if explicit := command.values["session"]; explicit != "" && explicit != evidence.Session {
		return mcp.CurrentBinding{}, localipc.NewError("binding_mismatch", "needs_rebind")
	}
	return mcp.CurrentBinding{
		Session: evidence.Session, BindingEpoch: evidence.BindingEpoch,
		Caller: &mcpRuntimeCaller{bindingEpoch: evidence.BindingEpoch, dir: client.RuntimeDir, profileID: client.ProfileID},
	}, nil
}
