# Install the Tessaro preview

Use `v0.3.0-preview` with a new mailbox profile. Keep older PeerTurn data
separate. The installer selects the exact release and requires no GitHub CLI.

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

## What the installer verifies

The [release workflow](../.github/workflows/release.yml) signs
`tessaro_0.3.0-preview_checksums.txt` as
`tessaro_0.3.0-preview_checksums.txt.sigstore.json`. The exact signer identity is
`https://github.com/temirlankasen/tessaro/.github/workflows/release.yml@refs/tags/v0.3.0-preview`,
with OIDC issuer `https://token.actions.githubusercontent.com` and the same
trusted cosign/Sigstore roots. Verification follows
[Sigstore's blob verification contract](https://docs.sigstore.dev/cosign/verifying/verify/).
Cosign 3.1.3 includes the
[legacy-bundle verification fix](https://github.com/sigstore/cosign/releases/tag/v3.1.3).
An invitation's `installed-preview/v1` policy hash is not a publisher signature.
CI signs keylessly using GitHub OIDC inside the release runner. Compromising
that workflow, its dependencies or tag-push authority can produce valid
signatures/attestations; these checks authenticate CI identity, not code safety.

The authenticated archive contains the binary and a minimal marketplace for
each host. Tests are excluded from plugin payloads. The installer copies the
same verified binary into the Codex hook package, writes a local file inventory,
and installs to:

- `~/.local/bin/tessaro` (put `~/.local/bin` on `PATH`).
- `~/.local/share/tessaro/0.3.0-preview` (packaged marketplace).

An existing version directory is refused: inspect it and explicitly remove or
archive it before reinstalling. The installer never silently replaces plugin
configuration. The same OS account remains trusted; the inventory detects later
content changes, not an attacker who can rewrite both files and trust metadata.
Native hook trust approval is controlled by the host, never by Tessaro.

```sh
export PATH="$HOME/.local/bin:$PATH"
tessaro version
tessaro setup claude
# or, for Codex with the shared app-server
tessaro setup codex --shared
```

Setup matches every regular package file against the installer-created
inventory before invoking the host CLI with fixed argv. It reads the host's
marketplace list as JSON after registration and refuses a different source.
After install/update, it matches the observable installed plugin files against
the inventory; unknown/missing JSON, files or changed hashes fail closed.
Claude exposes its installPath (and optional readFromFolder); Codex exposes the
local source path, not an attestation of its running cached code. These checks
are reported as **matched**, not independently verified. Claude installs/updates
`tessaro@tessaro` and configures `tessaro_binary` to the absolute matched
package executable. Run `/reload-plugins` in the selected Claude
session or resume that same session if required. Codex may need restart/resume
of the same thread. Review and accept actual hook trust prompts. Neither setup
nor a shell exit proves activation, current-session binding or model delivery.
See [Claude](m3.md) and [Codex](m4.md) for the original native evidence and
[runtime policy](spec/versions.md) for current version admission.
No setup step changes permission mode, model, effort or persona.

For an independently verified local package, pass its inventory hash through a
trusted channel. Setup does not treat a digest read from an untrusted download
as publisher authentication:

```sh
tessaro setup codex --path /verified/release --sha256 TRUSTED_INVENTORY_SHA256
```

## First connection with Claude Code

Use Claude Code 2.1.306 or later and activate the matching plugin.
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

For Codex 0.163.0 or later, use the shared app-server. Run
`tessaro init --codex-current --file-permissions` in the chosen loaded
thread's tool child. Follow the [Codex skill](../adapters/codex/plugin/skills/tessaro/SKILL.md)
for daemon and thread checks. Never paste an invitation into Codex.

## Human stdin and private file alternative

A human may run `tessaro join --link-stdin --current` in the selected session's
tool-child terminal, paste into stdin and send EOF. A tool command containing a
heredoc or literal invitation can expose it in shell argv/history and is unsafe.

If stdin cannot be supplied interactively, the human first creates a file with
mode `0600` atomically, under the same trusted OS account:

```sh
umask 077
invite_file=$(mktemp "${TMPDIR:-/tmp}/tessaro-invite.XXXXXXXX")
cat > "$invite_file"
# Human pastes the complete invitation at stdin, then sends EOF.
```

The human gives only the path to the selected agent, which may run
`tessaro join --link-stdin --current < /human-supplied/private-file` and remove
the file after use. The CLI reads stdin and does **not** validate that file's
ownership or mode; the human is responsible for both. An agent's default-mode
file-write followed by chmod does not protect the initial write. Never construct the file from a secret in a tool command.
