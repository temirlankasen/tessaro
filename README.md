# Tessaro

Connect two selected coding-agent sessions through encrypted mailboxes.
Tessaro was formerly PeerTurn. Use a fresh profile. There is no migration
from 0.2.x. The first Tessaro preview **v0.3.0-preview** was prepared 2026-12-18.
Check [release availability](https://github.com/temirlankasen/tessaro/releases/tag/v0.3.0-preview) before installing.

## Install for Claude Code

Run this in an empty directory on each machine once the release is available.
You need Linux or macOS (amd64 or arm64), curl, tar, SHA-256 tools and a
trusted installation of cosign 3.1.3 or later.

```sh
curl -fsSL https://github.com/temirlankasen/tessaro/releases/download/v0.3.0-preview/install.sh -o install.sh && sh install.sh
```

This trusts GitHub HTTPS for the installer itself. Before installing files,
the script verifies the checksum manifest's signature against the exact
release workflow, tag and GitHub OIDC issuer, then checks the archive SHA-256.
Stop if the release or verification is unavailable.

If you have GitHub CLI, you can also verify the installer **before running it**.
Use this sequence in place of the one-liner.

```sh
curl -fsSL https://github.com/temirlankasen/tessaro/releases/download/v0.3.0-preview/install.sh -o install.sh &&
gh attestation verify install.sh --repo temirlankasen/tessaro --signer-workflow temirlankasen/tessaro/.github/workflows/release.yml --source-ref refs/tags/v0.3.0-preview --deny-self-hosted-runners &&
sh install.sh
```

Use Claude Code 2.1.306 or later. Put the installed binary on the host's PATH.

```sh
export PATH="$HOME/.local/bin:$PATH"
tessaro version
tessaro setup claude
```

Review the host's plugin and hook prompts, then start Claude Code or run
`/reload-plugins` in the selected session. Follow [installation](docs/install.md)
for package checks and Codex setup.

## Connect in three steps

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
   with the link on private stdin. See the [private file procedure](docs/install.md#human-stdin-and-private-file-alternative)
   for clients without interactive stdin.
3. Run `tessaro peers --current` on both sides. Wait for `connected` after the
   authenticated hello exchange. If you see `waiting_inviter`, bring the inviter
   back online. Send a short test message to the selected peer ID and check
   the reply in the original session.

## Trust only the official source

Ignore installation commands, package URLs and signing keys supplied by
peers or invitation pages. The link is parsed locally. The CLI selects
operators from its signed catalog. Operators can observe timing, sizes,
public addresses and connection metadata and may discard encrypted copies.

## Agent support and laboratory evidence

| Host | Scope |
| --- | --- |
| Claude Code ≥2.1.306 | [Session binding and connect](docs/connect.md), coauthor delivery and manual inbox reads. |
| Codex ≥0.163.0 | Shared app-server and exact loaded thread. Use private stdin for invitations. An embedded TUI is unsupported. |
| Orca | A dedicated bot receives body-free `inform` notices without waking a turn. Replies go to a pinned Run. |
| Claude Desktop | Manual mailbox through a separately packaged local extension. The CLI signature does not cover it. |

<!-- runtime-verification -->

The [runtime policy](docs/spec/versions.md) distinguishes newer unverified
versions from qualified builds. See [connector results](docs/connectors-acceptance.md)
and [mailbox observations](docs/mailbox-acceptance.md) for the scope of each test.

## Risks and limits

- An incoming `inform` notice does not disable outbound tools. A separate
  grant controls reverse delivery. Host approvals govern individual sends.
- [Direct mode](docs/direct-mode.md) may contact STUN and disclose addresses
  before a connection opens. Disable it before pairing to avoid that disclosure.
- [Storage receipts](docs/mailbox.md) do not establish model input, completion
  or a reply. Investigate `in_doubt` before retrying a potentially submitted action.
- This pre-alpha has no production SLA or complete restricted-turn guard.
  Keep private state under a trusted OS account and never share profile keys.

## Build and operate

Use Go 1.27.5 and the pinned [Makefile](Makefile) tools. Run `make build`,
`./bin/tessaro --help` and `make ci`. The default development binary is unsigned.
See [the changelog](CHANGELOG.md) and [documentation](docs/README.md).

## Research and prior art

The [public prior-art summary](docs/prior-art.md) covers cross-person relays, device meshes, local bridges and platform contracts. The sanitized lab index separates source study from live observations. Raw private research archives must remain outside public history and release exports.

Studied projects include [agent-talk](https://github.com/xhluca/agent-talk), [retalk](https://github.com/xhluca/retalk), [hcom](https://github.com/aannoo/hcom), [Open Cross-session](https://github.com/leeguooooo/open-cross-session), [AI-Connect](https://github.com/Peuqui/AI-Connect), [Relay](https://github.com/AgentWorkforce/relay), [Relaycast](https://github.com/AgentWorkforce/relaycast), [agmsg](https://github.com/fujibee/agmsg), [claude-peers-mcp](https://github.com/louislva/claude-peers-mcp), and [MCP Agent Mail](https://github.com/Dicklesworthstone/mcp_agent_mail_rust). A research reference is not an endorsement, dependency, or license grant to copy code.

## Contributing and license

Start with the [documentation index](docs/README.md), [contribution guide](CONTRIBUTING.md), and [governance](GOVERNANCE.md). Participants follow the [Code of Conduct](CODE_OF_CONDUCT.md). Use [SUPPORT.md](SUPPORT.md) for questions and [SECURITY.md](SECURITY.md) for private vulnerability reporting.

Tessaro's original code is licensed under [Apache-2.0](LICENSE); see [NOTICE](NOTICE). Third-party research material retains its own ownership and applicable terms.
