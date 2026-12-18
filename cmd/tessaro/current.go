package main

import (
	"context"
	"os"

	"github.com/temirlankasen/tessaro/internal/claudeipc"
	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
)

func currentSession(ctx context.Context, command cliCommand, client localipc.Client) (string, error) {
	if thread := os.Getenv("CODEX_THREAD_ID"); thread != "" {
		return codexCurrentThread(command, thread)
	}
	if command.name == "session bind" {
		return claudeipc.BindCurrent(ctx, client)
	}
	evidence, err := claudeipc.ResolveCurrentEvidence(ctx, client)
	return evidence.Session, err
}

func codexCurrentThread(command cliCommand, thread string) (string, error) {
	if os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET") != "" || os.Getenv("CLAUDE_CODE_MESSAGING_TOKEN") != "" {
		return "", localipc.NewError("binding_mismatch", "needs_rebind")
	}
	if command.name == "session bind" || command.name == "session unbind" {
		return "", localipc.NewError("unsupported", "unsupported")
	}
	// A native UUID selects a thread. Only the daemon can verify it.
	return thread, nil
}

func currentMCPBinding(ctx context.Context, command cliCommand) (string, string, error) {
	if thread := os.Getenv("CODEX_THREAD_ID"); thread != "" {
		session, err := codexCurrentThread(command, thread)
		return session, "", err
	}
	if os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET") == "" && os.Getenv("CLAUDE_CODE_MESSAGING_TOKEN") == "" {
		// Codex starts MCP from its app-server environment, not a tool child.
		// Only a later host tools/call can select its exact native thread.
		return "", "", nil
	}
	client, err := daemon.SelectedClient()
	if err != nil {
		return "", "", err
	}
	evidence, err := claudeipc.ResolveCurrentEvidence(ctx, client)
	return evidence.Session, evidence.BindingEpoch, err
}
