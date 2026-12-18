// Tessaro connects explicitly selected coding-agent sessions.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/temirlankasen/tessaro/internal/version"
)

const usage = `Usage: tessaro <command>

Commands:
  init [--codex-current]  Initialize a fresh mailbox profile
  init --orca-bot ID --orca-run RUN --file-permissions  Pin a dedicated Orca return mailbox
  init --desktop --file-permissions  Initialize a manual Claude Desktop mailbox
  orca rebind --session LABEL  Rebind the same Run to this dedicated terminal
  orca replies --session LABEL --message ID  Inspect replies in the pinned Run
  setup claude|codex [--path DIR --sha256 PIN] [--shared for Codex]  Install a verified local release plugin
  connect [--no-invite] [--json]  Start the private daemon and print a coauthor link for the current Claude session
  daemon start|stop|status  Control the foreground local daemon
  upgrade [--check] [--verbose] [--json]  Install the latest signed release, update plugins and restart the daemon
  keys isolate [--state-dir DIR]  Rotate a stopped store into the OS keystore
  invite create --current  Create a coauthor invitation for the native session
  join     Consume a coauthor link from stdin for the selected session
  peers|send|reply|inbox|receipt|status|doctor  Local JSON commands
  direct on|off --peer ID --current  WebRTC is on by default and shares your public IP. Use --mail-only on connect, invite create or join.
  routes set|export|import  Change a peer's receiving operators
  grants [list] | grants revoke ID  List or revoke this session's grants
  mcp --current  Run the seven-tool stdio proxy using verified current-session binding
  mcp --desktop | --orca-bot ID  Run the manual mailbox proxy
  session bind --current  Bind the current Claude Code session using its native socket
  session unbind          Disconnect Claude and invalidate its grants
  delivery resolve ID --sent|--not-sent  Reconcile ambiguous delivery (Codex: --sent only)
  adapter claude  Private Claude Code mod helper
  version  Show version and build metadata
  help     Show this help

Tessaro is pre-alpha. Claude Code >=2.1.306 and Codex >=0.163.0 shared daemon
coauthor/inform adapters are experimental. Newer versions are newer_unverified
with full existing functionality. Codex embedded TUI is unsupported.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runInput(args, os.Stdin, stdout, stderr)
}

func runInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "setup" {
		return runSetup(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "upgrade" {
		return runUpgrade(args[1:], stdout, stderr)
	}
	if len(args) > 0 && localCommand(args[0]) {
		return runLocal(args, stdin, stdout, stderr)
	}
	if len(args) == 2 && args[0] == "help" {
		return writeUsage(stdout, args[1:])
	}
	output, destination, code := usage, stdout, 0
	switch {
	case len(args) > 1:
		output = "tessaro: expected exactly one command\n\n" + usage
		destination, code = stderr, 2
	case len(args) == 0:
	case args[0] == "help", args[0] == "--help", args[0] == "-h":
	case args[0] == "version":
		output = version.String() + "\n"
	default:
		output = fmt.Sprintf("tessaro: unknown command %q\n\n%s", args[0], usage)
		destination, code = stderr, 2
	}
	if _, err := io.WriteString(destination, output); err != nil {
		return 1
	}
	return code
}
