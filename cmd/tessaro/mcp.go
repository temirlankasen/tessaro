package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"sync"

	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/mcp"
)

func runMCP(ctx context.Context, command cliCommand, stdin io.Reader, stdout, stderr io.Writer) int {
	options, err := mcpOptions(ctx, command)
	if err != nil {
		return writeMCPFailure(stderr, err)
	}
	if err := mcp.Serve(ctx, stdin, stdout, options); err != nil {
		return writeMCPFailure(stderr, err)
	}
	return 0
}

func mcpOptions(ctx context.Context, command cliCommand) (mcp.Options, error) {
	if command.flags["desktop"] {
		if command.flags["current"] || command.values["session"] != "" || command.values["orca-bot"] != "" {
			return mcp.Options{}, invalidArguments()
		}
		return mcp.Options{Session: daemon.DesktopSession, Manual: true, Caller: &mcpRuntimeCaller{desktop: true}}, nil
	}
	if bot := command.values["orca-bot"]; bot != "" {
		if command.flags["current"] || command.values["session"] != "" {
			return mcp.Options{}, invalidArguments()
		}
		command.values["session"] = "orca-" + bot
	}
	claude := os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET") != "" || os.Getenv("CLAUDE_CODE_MESSAGING_TOKEN") != ""
	if command.flags["current"] && claude {
		if os.Getenv("CODEX_THREAD_ID") != "" {
			return mcp.Options{}, localipc.NewError("binding_mismatch", "needs_rebind")
		}
		return mcp.Options{ResolveCurrent: func(ctx context.Context) (mcp.CurrentBinding, error) {
			return resolveClaudeMCPBinding(ctx, command)
		}}, nil
	}
	var bindingEpoch string
	if command.flags["current"] {
		session, epoch, err := currentMCPBinding(ctx, command)
		if err != nil {
			return mcp.Options{}, err
		}
		if explicit := command.values["session"]; explicit != "" && explicit != session {
			return mcp.Options{}, localipc.NewError("binding_mismatch", "needs_rebind")
		}
		command.values["session"] = session
		bindingEpoch = epoch
	}
	thread := os.Getenv("CODEX_THREAD_ID")
	if command.values["session"] == "" {
		command.values["session"] = thread
	}
	if command.values["session"] != thread {
		thread = ""
	}
	deferred := command.flags["current"] && command.values["session"] == ""
	if command.values["session"] == "" && !deferred {
		return mcp.Options{}, localipc.NewError("unbound", "unbound")
	}
	options := mcp.Options{Session: command.values["session"], Caller: &mcpRuntimeCaller{nativeThread: thread, bindingEpoch: bindingEpoch}, ExpectedBindingEpoch: bindingEpoch, CodexThread: thread}
	options.Manual = command.values["orca-bot"] != "" || thread != "" || deferred
	if deferred {
		options.ResolveCodex = func(nativeThread string) (mcp.Caller, error) {
			return &mcpRuntimeCaller{nativeThread: nativeThread}, nil
		}
	}
	return options, nil
}

type mcpRuntimeCaller struct {
	desktop                         bool
	profileID                       string
	mu                              sync.Mutex
	nativeThread, bindingEpoch, dir string
}

func (c *mcpRuntimeCaller) client(releasing bool) (localipc.Client, error) {
	dir := c.dir
	if !releasing || dir == "" {
		client, err := daemon.SelectedClient()
		if err != nil {
			return localipc.Client{}, err
		}
		dir = client.RuntimeDir
		if c.dir != "" && dir != c.dir || c.profileID != "" && c.profileID != client.ProfileID {
			return localipc.Client{}, localipc.NewError("needs_rebind", "needs_rebind")
		}
		client.NativeThread, client.BindingEpoch = c.nativeThread, c.bindingEpoch
		return client, nil
	}
	return localipc.Client{RuntimeDir: dir, ProfileID: c.profileID, NativeThread: c.nativeThread, BindingEpoch: c.bindingEpoch}, nil
}

func (c *mcpRuntimeCaller) Call(ctx context.Context, request localipc.Request) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Releasing existing authority must use its original endpoint even after
	// discovery changes or becomes unavailable.
	client, err := c.client(request.Method == "bye")
	if err != nil {
		return nil, err
	}
	return client.Call(ctx, request)
}

func (c *mcpRuntimeCaller) OpenCapability(ctx context.Context, session string) (json.RawMessage, func() error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.desktop && c.dir == "" {
		if session != daemon.DesktopSession {
			return nil, nil, localipc.NewError("binding_mismatch", "needs_rebind")
		}
		profile, err := ensureDesktop(ctx)
		if err != nil {
			return nil, nil, err
		}
		c.profileID = profile
	}
	client, err := c.client(false)
	if err != nil {
		return nil, nil, err
	}
	result, closeLease, err := client.OpenCapability(ctx, session)
	if err == nil {
		// Hosts may start before the daemon publishes discovery. Keep resolving
		// lazily until hello succeeds, then never move its authority elsewhere.
		c.dir, c.profileID = client.RuntimeDir, client.ProfileID
	}
	return result, closeLease, err
}
