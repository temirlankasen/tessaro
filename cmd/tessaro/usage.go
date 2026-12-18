package main

import (
	"io"
	"strings"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

// One usage line per command keeps `--help` and an invalid_arguments error
// answerable without reading the README: the error names the exact syntax.
var commandUsage = map[string]string{
	"orca rebind":      "tessaro orca rebind --session orca-BOT\n  Select the new plain terminal already bound to the same dedicated Run.",
	"orca replies":     "tessaro orca replies --session orca-BOT --message ID\n  Read matching bot replies from the dedicated Run without forwarding them.",
	"direct on":        "tessaro direct on --peer ID (--current | --session LABEL)\n  Allow WebRTC for this peer. It can reveal your public IP.",
	"direct off":       "tessaro direct off --peer ID (--current | --session LABEL)\n  Close this peer’s WebRTC channel and use mail only.",
	"routes set":       "tessaro routes set --peer ID --operators 134 --current|--session LABEL\n  Sign a new receiving route for this peer. Use ascending release catalog codes.",
	"routes export":    "tessaro routes export --peer ID --current|--session LABEL\n  Export the current encrypted update for trusted transfer.",
	"routes import":    "tessaro routes import --peer ID --stdin --current|--session LABEL\n  Verify and import one encrypted route update.",
	"init":             "tessaro init (--session LABEL | --desktop | --orca-bot ID --orca-run RUN [--orca-coauthor] | --codex-current) --file-permissions [--state-dir DIR]\n  Initialize a fresh mailbox profile. Claude sessions use tessaro connect.",
	"connect":          "tessaro connect [--no-invite] [--mail-only] [--reuse] [--lifetime 24h] [--json]\n  Initialize a profile, start the daemon, bind the current Claude session and print a coauthor link. --reuse prints the latest unused link.",
	"daemon start":     "tessaro daemon start [--state-dir DIR] [--desktop-notify]\n  Run the daemon in the foreground (tessaro connect starts it detached).",
	"daemon stop":      "tessaro daemon stop [--json]",
	"daemon status":    "tessaro daemon status [--json]",
	"invite create":    "tessaro invite create --current [--mail-only] [--lifetime 24h] [--reuse] [--json]\n  Print a coauthor link for this session; --reuse prints the latest unused link again.",
	"invite list":      "tessaro invite list --current [--json]\n  List this session's unused invitations with their expiry.",
	"invite revoke":    "tessaro invite revoke ID --current [--json]\n  Withdraw an unused invitation.",
	"join":             "tessaro join --current --link-stdin [--mail-only] [--json] < link.txt\n  WebRTC can reveal your public IP. Use --mail-only to disable it. In Codex, use private terminal stdin only.",
	"peers":            "tessaro peers [--current|--session LABEL] [--json]",
	"send":             "tessaro send --current --peer ID --kind coauthor --stdin [--json] < body.txt",
	"reply":            "tessaro reply --current --message ID --stdin [--json] < body.txt",
	"inbox":            "tessaro inbox --current [--after CURSOR] [--json]",
	"receipt":          "tessaro receipt --current ID [--json]",
	"status":           "tessaro status [--current|--session LABEL] [--json]",
	"doctor":           "tessaro doctor [--current] [--json]\n  Check the daemon, relay, binding, hook, certificate and links; print what to do.",
	"grants list":      "tessaro grants list --current [--json]",
	"grants revoke":    "tessaro grants revoke ID --current [--json]\n  End the link that uses this grant.",
	"mcp":              "tessaro mcp (--current | --desktop | --orca-bot ID)\n  Run the stdio MCP proxy for the current session (registered by tessaro setup).",
	"session bind":     "tessaro session bind --current [--json]\n  Bind this Claude Code session to the daemon; normally automatic.",
	"session unbind":   "tessaro session unbind [--current] [--json]\n  Disconnect this session and invalidate its grants.",
	"delivery resolve": "tessaro delivery resolve ID --current --sent|--not-sent [--json]\n  Settle a delivery the daemon could not confirm.",
	"keys isolate":     "tessaro keys isolate [--state-dir DIR] [--json]",
}

func helpRequested(args []string) bool {
	for _, arg := range args[1:] {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// commandName resolves `grants revoke` and friends the way parseCommand does,
// so help follows the same spelling the parser accepts.
func commandName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	name := args[0]
	if _, ok := commandUsage[name]; ok {
		return name
	}
	if len(args) > 1 && !strings.HasPrefix(args[1], "--") {
		if _, ok := commandUsage[name+" "+args[1]]; ok {
			return name + " " + args[1]
		}
	}
	if name == "grants" {
		return "grants list"
	}
	return name
}

func usageFor(args []string) string {
	name := commandName(args)
	if text, ok := commandUsage[name]; ok {
		return "Usage: " + text + "\n"
	}
	names := []string{}
	for candidate := range commandUsage {
		if strings.HasPrefix(candidate, name+" ") {
			names = append(names, "  "+commandUsage[candidate][:strings.Index(commandUsage[candidate], "\n")+1])
		}
	}
	if len(names) > 0 {
		return "Usage:\n" + strings.Join(names, "")
	}
	return usage
}

func writeUsage(stdout io.Writer, args []string) int {
	if _, err := io.WriteString(stdout, usageFor(args)); err != nil {
		return 1
	}
	return 0
}

// withUsage turns a bare invalid_arguments into an answer: the exact syntax.
func withUsage(err error, args []string) error {
	public := localipc.PublicError(err)
	if public.Code != "invalid_arguments" {
		return err
	}
	text := strings.TrimSuffix(usageFor(args), "\n")
	return localipc.Explain(public.Code, public.State, strings.ReplaceAll(text, "\n", " "))
}
