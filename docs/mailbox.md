# Tessaro mailbox preview

This development build uses fresh local profiles and a fixed set of public Nostr operators. Keep any older profile in a separate directory. There is no automatic migration. The release binary carries the operator list. A development build has no release signature.

For a selected Claude Code session run `tessaro connect`. On the other machine run `tessaro connect --no-invite` from the receiving session. Transfer the single-use link through a trusted channel. Use `tessaro join --current --link-stdin` to import the complete link. Never pass the link as a command argument. The reserved `tessaro.invalid` address is for local parsing only. Anyone who obtains a copy before use can race the intended recipient.

**Coauthor grants the remote agent the receiving agent's normal capabilities.** Peer text may affect later owner turns. A profile, discovery, or mailbox address alone confers no permission. This change adds no new native agent binding or restricted-turn guard.

While the inviter is asleep, the join remains in `waiting_inviter`. The request proves possession of the link and binds a temporary return address. The encrypted descriptor and claim separately sign the pair addresses, operator set and route epoch. The inviter consumes a single claim locally. Only the authenticated hello exchange completes the link. Local revocation stops new admission. Operators may keep encrypted copies.

## Delivery evidence

- The three pinned operators are auth.nostr1.com, relay.nostri.me and relay.monostr.com. They may observe IP addresses, transport public keys, timing and sizes. The client rejects redirects. The operators offer no durability guarantee.
- `sender_stored` means local custody. In the peers JSON, `operator_copies` counts complete positive publication acknowledgments by message. With fewer than two copies, keep the sender online. Even three copies can disappear.
- `receiver_stored` requires verified peer evidence. The sender retains the immutable packet until confirmed or terminal. A parked future does not start an agent. `missing_sequence` reports a gap. Signed progress can retire controls. Only a specific expired sequence with clock grace may close a missing slot.
- Storage, adapter acceptance, model input and completion stay distinct. An uncertain authorized call enters `in_doubt`. No automatic resubmission of the call follows.
- A signed `rejected` receipt identifies a refusal by the recipient. Local `expired_unconfirmed` means the sender reached the deadline without evidence of receipt. It cannot establish whether the peer acted.
- `operator_failures` lists individual read failures. One unavailable operator leaves the other subscriptions active. The in-memory history cursor belongs to one route and operator. A process restart reads the full nine-day horizon to protect buffered frames that never reached durable custody.

## Direct delivery

The development daemon tries a Pion WebRTC data channel between connected coauthors. This reveals public IP addresses to the partner and contacts the configured STUN service. To keep a profile on mail only, start its daemon with `TESSARO_MAIL_ONLY=1`. Set this in the environment of the process starting the daemon, including `tessaro connect` when it starts a new daemon. An already running daemon keeps its startup policy.

Initial sends use the mailbox immediately while ICE gathers candidates. The initiator requires a fresh signed readiness heartbeat. Each endpoint reserves the next attempt before gathering. The interval starts at two minutes, doubles to one hour and resets when a pair opens. The failed-path test recorded five attempts and ten signals in one simulated hour, with zero offers to a mail-only peer.

Offers and answers use short-lived signed, HPKE-encrypted control packets inside mailbox events. They include a DTLS fingerprint, a random attempt ID and a generation recorded in the local sealed journal. Each answer must match the outstanding offer. The signed outer expiration matches the signal deadline and is only a storage hint for the operator. The receiver enforces the inner 120-second maximum. Only public IPv4 UDP candidates are exchanged. Related LAN addresses are stripped. No TURN server is configured.

Once connected, `ice_pair` in the peers JSON and the local connection log report the selected candidate types and protocols without addresses. Original ciphertext stays in the outbox. A channel failure or one second without signed confirmation triggers mailbox delivery of the same packet. Both paths enter the same recipient transaction and replay checks.

The [two-network mailbox test](mailbox-acceptance.md) used synthetic bytes. Two operators returned the full packet and response on the second run. The stricter all-three read criterion remains unmet.

The direct path was tested with two isolated Pion network stacks and a simulated signaling mailbox. `TestPionSignedMailboxRoundTrip` observed `host/udp->host/udp` and verified signed receiver storage with the mailbox offline. Loopback tests also cover maximum packet size. A [live WebRTC exchange](mailbox-acceptance.md#live-webrtc-exchange-2026-12-18) between two networks also completed. Connectivity across two strict NATs remains unproven.

## Changing a receiving route

The release catalog assigns 1 to auth.nostr1.com, 2 to relay.nostri.me, 3 to relay.monostr.com and 4 to relay.nostrcheck.me. An initial invitation still uses 123. Only a release can add a hostname. An established recipient chooses two to four catalog codes in increasing order for each direction.

Run `tessaro routes set --current --peer PEER --operators 134` to replace operator 2 with 4 for mail you receive. The daemon signs a higher epoch for the same pair address inside the encrypted control channel. It reads both sets until the peer acknowledges that exact epoch, address and selection. The peer switches future writes and reschedules retained ciphertext. A repeated change is idempotent. A stale, conflicting, revoked or differently addressed update is rejected. No grant changes.

When the old path is lost, use `tessaro routes export --current --peer PEER` and transfer the encrypted output through a trusted channel. The other endpoint imports it with `tessaro routes import --current --peer PEER --stdin`, selecting the sender's local peer ID. The import accepts only signed route controls from the established session. `tessaro peers --current --json` shows read and write sets and pending transitions. Explicit profiles can substitute `--session LABEL` for `--current`.
