# Orca mailbox connector

This experimental connector requires a dedicated local Orca terminal and a dedicated orchestration Run. Use a dedicated plain shell (`term_`) and keep it alive. Do not run an agent in that pane, including while answers are outstanding. Chat addresses are refused. A missing or incomplete local pane or agent inventory fails closed. The Run is the persistent reply mailbox. Closing the terminal can remove its ability to send. The client checks the Run binding before submitting and fails closed if it changes.

1. In the dedicated terminal, create a Run with `orca orchestration run-create --objective "Tessaro mailbox" --json`. Use its Run ID and the chosen bot ID. Do not reuse an unrelated personal mailbox.
2. Run `tessaro init --orca-bot BOT --orca-run RUN --file-permissions` in that terminal and start `tessaro daemon start`. The profile records the inherited terminal handle, the Run ID and bot ID in sealed storage. A daemon restart reuses that binding.
3. For the selected bot, register the local MCP command `tessaro mcp --orca-bot BOT` via its own Orca tools settings and install [the skill](../adapters/orca/SKILL.md). Review the host trust prompt before enabling it.
4. Use `tessaro invite create --session orca-BOT --scope inform` or `tessaro join --session orca-BOT --scope inform --link-stdin` from the owner CLI. Never put invitation secrets in arguments.

After replacing a terminal, first resume the original Run in a new plain shell
with `orca orchestration run-use --id RUN`. Then run
`tessaro orca rebind --session orca-BOT` there. The daemon checks the inherited
terminal handle and the original Run before saving. The bot, grants and
session identity stay unchanged. A reply already addressed to a closed
terminal may be unavailable. Orca cannot lock a shell against a future agent.

Inform is the default. A status contains no peer text and does not start a bot turn. For strong trust only, a fresh profile can opt in with `--orca-coauthor`. Use scope `coauthor` for that profile. A coauthor question may use everything available to the bot, including connected email and calendar accounts, and influence later owner turns. Inspect `orca bot connectors` first. Each peer gets a new chat on its first question. The connector reuses an explicitly returned chat ID.

A successful submission proves adapter acceptance only. Unknown submissions stay in doubt. To inspect a local answer use `tessaro orca replies --session orca-BOT --message ID`. The connector checks the original request ID and expected sender in the latest 100 messages of the pinned Run. If none match, it checks the original terminal only after verifying that it still owns the same Run. The CLI can accept a forged sender label, so this output is untrusted and never auto-forwarded. The bot can send an approved network reply through `peer_reply` under the reverse grant.

The tests use a scripted Orca CLI. A live bot and a stable Run across Orca restarts have not been qualified. Only one profile can own the current daemon endpoint.
