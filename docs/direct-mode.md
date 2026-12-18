# WebRTC and mailbox delivery

WebRTC is on by default for an eligible pair with mutual coauthor grants.
It may reveal your public IP to the peer during negotiation, even if the
channel never opens. Encrypted mailbox delivery remains available.

To decline WebRTC before the first attempt, use one of these forms in the
selected session. Only the local side records this choice.

- `tessaro connect --mail-only` when creating a Claude Code invitation.
- `tessaro invite create --current --mail-only` on a bound native client.
- `tessaro join --current --link-stdin --mail-only` in a private owner terminal.
- `peer_join({"mail_only":true})` after an owner paste in bound Claude Code.
  Never paste a link into Codex. Use private terminal stdin there.

For a manual mailbox, replace `--current` with `--session LABEL --scope inform`
during pairing. An inform-only profile cannot establish a direct channel.

For an existing pair, look up its ID in `tessaro peers --current`. Use
`tessaro direct off --peer ID --current` or `tessaro direct on --peer ID --current`.
Use `--session LABEL` in place of `--current` for a manual mailbox. The setting
is owner-only and survives restarts and relinking. Reusing a pending invitation
requires the same original setting. The daemon-wide `TESSARO_MAIL_ONLY=1`
override takes precedence. Enabling WebRTC does not bypass grant checks, peer
readiness, retry delays or network restrictions.

In peer output, `direct` is the local preference. Only a nonempty `ice_pair`
indicates an established direct path. Switching off closes that path immediately.
It cannot retract previously published signals or hide an already observed IP.
