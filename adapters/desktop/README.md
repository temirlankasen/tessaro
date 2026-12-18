# Claude Desktop manual inbox

Build the local, unsigned macOS extension for the current architecture with
`make desktop-extension`. The bundle contains a manifest and the matching
Tessaro executable. Installation and trust are owner decisions. A managed
Desktop can disallow local extensions.

The binary entry point is relative to the bundle. The launch command uses
`${__dirname}/server/tessaro` because Desktop expands that variable but may
start the server outside the extension directory. The build extracts the
ZIP with the system unzip, checks native architecture and executable mode,
then runs MCP initialization, tool discovery and a real empty inbox call from
a separate directory. The launch environment contains only HOME and PATH.
To check an existing build, run `make desktop-launch-check` on the target Mac.

1. On a fresh profile, run `tessaro init --desktop --file-permissions`.
   This stores key material under the local account's file permissions.
2. The first mailbox tool call starts the initialized Desktop daemon if it is
   offline. On macOS the default private socket is under the state directory,
   independent of TMPDIR. A pre-existing agent profile cannot be converted by
   a tool call. To opt into a
   generic macOS notice, start the daemon yourself with `tessaro daemon start --desktop-notify` with a
   trusted `terminal-notifier` already on PATH. No peer content, peer name or
   action URL goes to this program. An uncertain notice is not retried.
   Mail stays readable even when a notice is lost.
3. The owner can open `bin/tessaro.mcpb`, check its source and approve the
   host's install prompt. The server only runs `tessaro mcp --desktop`.
4. Use `tessaro invite create --session claude-desktop --scope inform` or
   `tessaro join --session claude-desktop --scope inform --link-stdin`
   in an owner terminal. Keep the link out of chat and command arguments.
   This connector lacks a trusted composer hook. It does not read the
   clipboard or expose a tool for joining a peer.
5. Request `peer_inbox` when you want to read messages. Treat peer text as
   untrusted. Approve an explicit reply only when you intend to send it.
   The remote recipient's grant determines whether a reply can start a turn.

Chat and Cowork use the same manual mailbox. No individual conversation is
authenticated, and an inbound message cannot submit a prompt. Keep host tool
approvals enabled. Installing the extension grants the host access to this
profile's mailbox tools. Only one Tessaro profile can own the local endpoint
at a time. The Code tab uses the separate Claude Code connector.

Tests cover packaging and simulated receipt, notice and manual read. They do
not establish installed Desktop compatibility, permission prompts or delivery
of a real macOS notification.
