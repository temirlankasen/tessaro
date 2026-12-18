# Connector checks, 2026-12-18

These checks used temporary profiles, the binary built at `02cc1f2` and synthetic data. No owner credentials, installed client settings, real model service, production bot or Desktop installation were used. The test ran on two Apple Silicon Macs. Both clients used loopback HTTP model fixtures, one speaking the Messages API and the other the Responses API. Each fixture emitted a predetermined tool request. Only the specific test commands were approved.

## Claude Code to Codex and back

The local interactive Claude Code 2.1.346 process loaded the development plugin and proved its native session to Tessaro. Its tool child created an invitation with stdout redirected into a private file. A private SSH pipe carried the single-use invitation to the other Mac. The remote interactive Codex 0.163.0 TUI used an isolated app-server over a private Unix socket. Its tool child bound the loaded thread and read the link via `--link-stdin`. A tool under the default sandbox could not inspect the socket. The test used individual approvals for commands requiring access to the temporary socket. Neither machine signed into a model provider.

| Observation | Measured interval |
| --- | --- |
| Both daemons first observed connected after the Codex join returned `waiting_inviter` | ≤17.6 s, sampled |
| Claude send approval to the Codex model fixture receiving the signed message's framed text | 0.99 s |
| Codex reply approval to the Claude model fixture receiving the return frame | 1.28 s |
| First approval through receipt of the return frame, including the wait for reply approval | 13.69 s |

Clock differences between machines were not calibrated. These are wall-clock observations, not latency guarantees. The peers reported no selected ICE pair before, during or after this exchange. The observed path was the encrypted mailbox. Nostri was offline. No message or receipt was sent via the coordination pipe. The return frame was also present in the isolated Claude transcript.

This proves delivery to real client input, tool execution and a correlated return to Claude with scripted model output. It does not establish real model behavior, unattended tool approval, a production plugin installation, a specific NAT type or WebRTC success for this pair.

## Invitation handling

The real Claude mod hid a synthetic marker from the local model fixture, transcript and history in a plain prompt, a long paste and a slash command. Bridge redaction was tested with the JavaScript harness only. An earlier hook, disabled plugin or unrelated native logging surface can still see the original input.

On Codex 0.163.0 an isolated, explicitly trusted and enabled UserPromptSubmit hook blocked a synthetic mailbox URL before a request reached the local model fixture. The next ordinary turn reached the fixture without the marker. The marker remained in local `history.jsonl`. With the hook disabled the marker reached the fixture. Use private owner terminal stdin for joining. Never paste a real invitation into Codex.

## Orca address check

A disposable local Run and two plain terminals exercised initialization, rejection of a replacement terminal outside the Run, and successful rebind after resuming the original Run. The CLI needed access to the local Orca socket through its normal HOME. All Tessaro state, IPC, cache, configuration and data paths were temporary. No bot message was sent. Rebinding alone does not establish reply delivery or chat isolation with a live bot.

## Dedicated Orca test bot, 2026-12-18

An owner-created test bot on one Mac was paired separately with interactive
Claude Code 2.1.311 and Codex 0.163.0 on a second Mac. Only that bot received
the temporary Tessaro MCP server. It used an isolated coauthor profile and a
dedicated plain terminal and Run. The other Mac used disposable profiles and
local HTTP model fixtures with one-time approvals for specific commands.
The bot was real. The remote model outputs were scripted. Both links used
mail. The direct preference was on, neither endpoint logged an established
channel and neither reported a selected ICE pair. Nostri reported intermittent
unavailability. No failure was attributed to a particular NAT.

| Pair | Evidence |
| --- | --- |
| Orca → Claude Code → Orca | Both sides first observed connected within 19.5 s of the join result. The bot used `peer_send`. The Claude model fixture received the framed request about 70.7 s after instructing the bot. The wait includes the bot turn. The return appeared in a separate bot chat 1.04 s after approval of the Claude reply command. The bot acknowledged the return marker in the pinned Run. |
| Codex → Orca → Codex | Both sides first observed connected within 28.8 s of the join result. A separate Orca chat received the packet 1.07 s after Codex send approval. The marker alone did not ask the bot to respond. A separate explicit test instruction requested `peer_reply`. The Codex model fixture received the result 49.9 s after that instruction, including the bot turn. |

Each returned packet matched the original message ID as its parent, its
conversation and the next hop in the receiving database. The clocks were
not separately calibrated. The measurements include tool and client overhead.

The installed Orca CLI returned a string-encoded payload with the originating
chat as sender. After fixing the adapter and restarting the same profile,
`orca replies` retrieved the two distinct correlated bot answers from the Run.
This local lookup never forwards answers automatically. The temporary server
registration, terminal and test profiles were removed. The bot and its test
chats remain under the owner's control. This does not prove long-term operator
availability, unattended operation, installed Desktop behavior or reuse of
an existing bot chat for a second network packet.

## Installed Desktop and live models, 2026-12-18

The 0.0.2 extension initialized and listed tools but could not read mail
when Desktop supplied no TMPDIR or XDG environment. For 0.0.3 a cold first
tool request started an explicitly initialized manual Desktop profile.
The installed command also passed initialize, tools/list and peer_inbox
from an unrelated directory with only HOME and PATH. A new Desktop chat
then read one pending inform message and replied once. It took roughly
0.78 s from send approval on the other Mac to Desktop custody and 0.81 s
from observed local reply custody to Codex user input. The Codex model for
this cross-machine run was a loopback fixture. The parent, conversation and
hop matched. This is evidence for manual chat use, not a Cowork test.

### Real-model sessions

Neither CLI was signed in on the second Mac. The model test ran on one
MacBook with separate sessions, isolated Tessaro profiles, temporary MCP
configuration, real Claude Sonnet 5.5 at medium effort, real GPT-6.2-Sol at
low effort, and the dedicated test bot. All pairs used encrypted mail with
WebRTC explicitly disabled. Each model had prior approval for one specific
synthetic response. Its reply included a small arithmetic result.

| Sender → receiver | To native input | To model's reply tool call | Return to original native input |
| --- | --- | --- | --- |
| Codex → Claude Code | 0.98 s | 2.62 s | 0.82 s |
| Claude Code → Codex | 1.01 s | 6.02 s | 0.95 s |

Transport intervals start with observation of the sender's local outbox
commit and end at the receiver's native user frame. The model interval
ends when the reply payload appears in its tool call. For the first row
a further 7.16 s elapsed from generation until the approved reply entered
the outbox. End-to-end times were 11.57 s and 8.03 s. Both original
request IDs, conversations and hops were matched to their returns.
Local queue sampling introduces subsecond uncertainty.

The test bot declined an outbound peer_send request without a direct
instruction from its owner. Its data outbox remained empty. A separate
question from Claude Code reached the bot adapter in about 1.29 s. The
correct arithmetic answer appeared in the dedicated Orca Run about 20 s
later, verified by the local correlated reply lookup. This answer was
native Orca mail and was never forwarded to the Claude session. The
refusal shows the model's behavior in this case, not deterministic
permission enforcement. Temporary servers, registrations and profiles
were removed. The installed Desktop mailbox was retained.
