package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/temirlankasen/tessaro/internal/adapters/orca"
	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/relay/auth"
)

func runLocal(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if args[0] == "adapter" {
		return runClaudeAdapter(args[1:], stdin, stdout, stderr)
	}
	if args[0] == "codex-hook" && len(args) == 1 {
		return runCodexHook(stdin, stdout)
	}
	if helpRequested(args) {
		return writeUsage(stdout, args)
	}
	command, err := parseCommand(args)
	if err != nil {
		if args[0] == "mcp" {
			return writeMCPFailure(stderr, err)
		}
		return writeFailure(stdout, stderr, withUsage(err, args))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if command.name == "mcp" {
		return runMCP(ctx, command, stdin, stdout, stderr)
	}
	if command.name == "connect" {
		return runConnect(ctx, command, stdout, stderr)
	}
	var client localipc.Client
	if command.flags["current"] {
		client, err = daemon.SelectedClient()
		if err != nil {
			return writeFailure(stdout, stderr, err)
		}
		session, bindErr := currentSession(ctx, command, client)
		if bindErr != nil {
			return writeFailure(stdout, stderr, bindErr)
		}
		if explicit := command.values["session"]; explicit != "" && explicit != session {
			return writeFailure(stdout, stderr, localipc.NewError("binding_mismatch", "needs_rebind"))
		}
		command.values["session"] = session
		if command.name == "session bind" {
			if err = json.NewEncoder(stdout).Encode(map[string]string{"session": session, "binding": "native_claude"}); err != nil {
				return 1
			}
			return 0
		}
		if command.values["scope"] == "" && (command.name == "join" || command.name == "invite create") {
			command.values["scope"] = "coauthor"
		}
	}
	if command.name == "init" {
		return runInit(ctx, command, stdout, stderr)
	}
	if command.name == "keys isolate" {
		return runKeyIsolation(ctx, command, stdout, stderr)
	}
	if command.name == "daemon start" {
		return runDaemon(ctx, command, stdout, stderr)
	}
	request, err := command.request(stdin)
	if err != nil {
		return writeFailure(stdout, stderr, withUsage(err, args))
	}
	if !command.flags["current"] {
		client, err = daemon.SelectedClient()
		if err != nil {
			return writeFailure(stdout, stderr, err)
		}
	}
	client.NativeThread = request.NativeThread
	if command.name == "doctor" && !command.flags["json"] {
		return runDoctor(ctx, client, request, stdout, stderr)
	}
	result, err := client.Call(ctx, request)
	if err != nil {
		if problem := localipc.PublicError(err); problem.Code == "unavailable" && problem.State == "offline" {
			return writeFailure(stdout, stderr, localipc.NewError("runtime_unavailable", "offline"))
		}
		return writeFailure(stdout, stderr, err)
	}
	if request.Method == "routes.export" {
		var raw string
		if json.Unmarshal(result, &raw) != nil || raw == "" {
			return writeFailure(stdout, stderr, invalidArguments())
		}
		result = []byte(raw)
	}
	var delivered []string
	notice := ""
	if request.Method == "inbox" {
		delivered, err = localipc.InformDeliveryIDs(result)
		if err != nil {
			return writeFailure(stdout, stderr, err)
		}
		notice = localipc.HeldNotice(result)
	}
	result = append(result, '\n')
	if n, writeErr := stdout.Write(result); writeErr != nil || n != len(result) {
		return 1
	}
	for _, id := range delivered {
		if _, err = client.Call(ctx, localipc.Request{Method: "inbox.delivered", Session: request.Session, MessageID: id}); err != nil {
			return writeMCPFailure(stderr, localipc.NewError("unavailable", "pending"))
		}
	}
	// stdout stays one JSON page for scripts. The explanation is for the
	// reader and comes after the acknowledgements, which depend on stdout only.
	if notice != "" {
		if _, err = io.WriteString(stderr, "tessaro: "+notice+"\n"); err != nil {
			return 1
		}
	}
	return 0
}

func stateDir(command cliCommand) (string, error) {
	if dir := command.values["state-dir"]; dir != "" {
		return dir, nil
	}
	return daemon.ConfiguredStateDir()
}

func runInit(ctx context.Context, command cliCommand, stdout, stderr io.Writer) int {
	if command.flags["desktop"] {
		if command.flags["codex-current"] || command.values["session"] != "" || command.values["orca-bot"] != "" {
			return writeFailure(stdout, stderr, invalidArguments())
		}
		command.values["session"] = daemon.DesktopSession
	}
	if bot := command.values["orca-bot"]; bot != "" {
		if command.flags["codex-current"] || command.values["session"] != "" || command.values["orca-run"] == "" {
			return writeFailure(stdout, stderr, invalidArguments())
		}
		command.values["session"] = "orca-" + bot
	} else if command.flags["orca-coauthor"] || command.values["orca-run"] != "" {
		return writeFailure(stdout, stderr, invalidArguments())
	}
	if command.flags["codex-current"] {
		thread := os.Getenv("CODEX_THREAD_ID")
		if thread == "" {
			return writeFailure(stdout, stderr, localipc.NewError("unbound", "unbound"))
		}
		if selected := command.values["session"]; selected != "" && selected != thread {
			return writeFailure(stdout, stderr, localipc.NewError("binding_mismatch", "unbound"))
		}
		command.values["session"] = thread
	}
	if command.values["session"] == "" || !command.flags["file-permissions"] {
		return writeFailure(stdout, stderr, invalidArguments())
	}
	if pin := command.values["relay-key"]; pin != "" && !auth.ValidRoutingKey(pin) {
		return writeFailure(stdout, stderr, invalidArguments())
	}
	dir, err := stateDir(command)
	if err != nil {
		return writeFailure(stdout, stderr, err)
	}
	options := initializationOptions(command, dir)
	if command.values["state-dir"] == "" {
		options.ConfigPath, err = daemon.DefaultConfigPath()
	} else {
		options.ConfigPath = filepath.Join(dir, "config.toml")
	}
	if err != nil {
		return writeFailure(stdout, stderr, err)
	}
	status, err := daemon.Initialize(ctx, options)
	if err != nil {
		return writeFailure(stdout, stderr, err)
	}
	if err := json.NewEncoder(stdout).Encode(status); err != nil {
		return 1
	}
	return 0
}

func initializationOptions(command cliCommand, dir string) daemon.InitOptions {
	o := daemon.InitOptions{StateDir: dir, RelayURL: command.values["relay"], SessionLabel: command.values["session"], FilePermissions: command.flags["file-permissions"], PinnedRelayKey: command.values["relay-key"]}
	if bot := command.values["orca-bot"]; bot != "" {
		o.Orca = &orca.Binding{Bot: bot, Run: command.values["orca-run"], From: os.Getenv("ORCA_TERMINAL_HANDLE"), Coauthor: command.flags["orca-coauthor"]}
		o.SessionLabel = o.Orca.Session()
	}
	if command.flags["codex-current"] {
		o.CodexThreadID = command.values["session"]
	}
	if command.flags["desktop"] {
		o.Desktop, o.SessionLabel = true, daemon.DesktopSession
	}
	return o
}

func runDaemon(ctx context.Context, command cliCommand, stdout, stderr io.Writer) int {
	dir, err := stateDir(command)
	if err != nil {
		return writeFailure(stdout, stderr, err)
	}
	configPath := filepath.Join(dir, "config.toml")
	if command.values["state-dir"] == "" {
		configPath, err = daemon.DefaultConfigPath()
		if err != nil {
			return writeFailure(stdout, stderr, err)
		}
	}
	if expected := command.values["expect-profile"]; expected != "" {
		cfg, readErr := daemon.ReadConfig(configPath)
		if readErr != nil || cfg.StateDir != dir || daemon.ProfileID(cfg.StateDir, cfg.Relay) != expected {
			return writeFailure(stdout, stderr, localipc.NewError("conflict", "rejected"))
		}
	}
	if err := daemon.Run(ctx, daemon.Options{StateDir: dir, ConfigPath: configPath, DesktopOnly: command.flags["desktop"], DesktopNotify: command.flags["desktop-notify"]}); err != nil {
		return writeFailure(stdout, stderr, err)
	}
	if err := json.NewEncoder(stdout).Encode(map[string]string{"state": "stopped"}); err != nil {
		return 1
	}
	return 0
}

func writeMCPFailure(stderr io.Writer, err error) int {
	if _, writeErr := io.WriteString(stderr, "tessaro: "+localipc.PublicError(err).Code+"\n"); writeErr != nil {
		return 1
	}
	return localipc.ExitCode(err)
}

func writeFailure(stdout, stderr io.Writer, err error) int {
	public := localipc.PublicError(err)
	if writeErr := json.NewEncoder(stdout).Encode(map[string]*localipc.Error{"error": public}); writeErr != nil {
		return 1
	}
	if _, writeErr := io.WriteString(stderr, "tessaro: "+public.Code+"\n"); writeErr != nil {
		return 1
	}
	return localipc.ExitCode(err)
}
