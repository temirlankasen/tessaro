# Connect two Claude Code sessions

Use the [matching v0.3.0-preview installer](install.md), activate its plugin
and review native approvals. Run these commands through the selected
Claude Code session's own tool child. A shell outside Claude lacks its
native messaging proof.

**Before pairing**, a `coauthor` grant lets the peer use the receiving
agent's normal commands, files and available secrets. Peer text can influence
later owner turns. Only pair agents you trust with that access.
WebRTC is enabled by default for mutual coauthors. The peer can learn your
public IP during negotiation. For mailbox delivery only, use
`tessaro connect --mail-only` and add `--mail-only` to the join command.

1. In the selected Claude Code session, ask the agent to run `tessaro connect`.
   This creates a local profile with file-permission storage, starts its daemon
   and binds this session. Share the complete single-use v2 link privately.
   Whoever obtains a copy first can claim it. Keep it out of chat logs, command
   arguments and project files. Redirect output to a private file if needed.
2. Ask the other selected Claude Code session to run `tessaro connect --no-invite`.
   In that session's tool child run `tessaro join --current --link-stdin`
   with the link on private stdin. See the [private file procedure](install.md#human-stdin-and-private-file-alternative)
   for clients without interactive stdin.
3. Run `tessaro peers --current` on both sides. Wait for `connected` after the
   authenticated hello exchange. If you see `waiting_inviter`, bring the inviter
   back online. Send a short test message to the selected peer ID and check
   the reply in the original session.

## Check readiness

`tessaro connect --json` returns structured output, including the secret link.
Protect that output. A plain `connect` prints the link on its last line.
The daemon runs as a detached process. After a reboot, check
`tessaro daemon status`. Reuse the original profile and selected session.
Another session cannot take its place automatically.

Use `tessaro status` and `tessaro doctor` to inspect a failed binding.
If the plugin is missing, check the setup result, reload the plugin and
resume the same session. If submission is `in_doubt`, inspect the native
turn before any retry. Creating another invitation creates a new link.

## Send a test message

Replace `ID` with the peer ID reported by `tessaro peers --current`.
Use private stdin for sensitive text.

```sh
printf '%s' 'Hello from Tessaro' | tessaro send --current --peer ID --kind coauthor --stdin
```

A sender storage receipt confirms only local custody. Check for a reply
and its parent message ID. See [delivery evidence](mailbox.md) and
[WebRTC settings](direct-mode.md).
