# Mailbox acceptance, 2026-12-18 (Almaty)

**Partial result.** The two-network test failed its requirement that every operator return a complete copy in both directions. This run does not qualify the transport for release.

The sender ran on macOS arm64 and the receiver on Linux amd64 over separate networks. Each process generated its own disposable key. A private pipe exchanged only public addresses and readiness signals. The sender published 4,097 random bytes in two independently wrapped parts per operator. The receiver published a SHA-256 digest of the recovered packet. Each read used a fresh subscription and independent assembly for each operator. The maximum publication pace was one part per two seconds per operator. The read window allowed up to two connection attempts per operator.

| Observation | Count |
| --- | --- |
| Operators accepting all outbound parts | 3 of 3 |
| Operators returning the complete packet to the receiver | 1 of 3 |
| Operators accepting the encrypted response | 3 of 3 |
| Operators returning a complete response to the sender | 2 of 3 |

The coordinating process did not receive a passing test result. Aggregate counters cannot identify the failing operators or establish why a read failed. No agent, grant or real message was involved. The temporary remote binary and directory were removed and absence was checked.

After this run a scripted socket reproduced an AUTH challenge crossing the end of the first subscription. The fix passes `TestMailChallengeCrossesEOSE` and `TestChallengeBoundToSocketAndFalseOK`. No second live publication was made. The cause of the live failures remains unresolved.

## Test boundaries

`make mail-probe` compiles the two test binaries without contacting operators. Only an explicit run of `TestLiveSynthetic` outside CI with `TESSARO_LIVE=synthetic` and `TESSARO_ROLE=sender` or `receiver` can exercise the live exchange. Use private control pipes for the first line from the receiver and the sender's address line in return. Forward the receiver's `ready` signal after publication. Discard address lines and retain only counts and the final outcome. Never record raw control streams.

## Second authorized run, 60-second read window

Both networks verified two independent operator copies and the returned digest matched. This meets the design minimum in both directions. The stricter all-three test failed. Each process used a fresh key. The remote executable and temporary directory were removed and absence verified.

| Operator | Complete writes, packet and response | Packet read | Response read |
| --- | --- | --- | --- |
| auth.nostr1.com | yes, yes | 1,025 ms | 1,520 ms |
| relay.nostri.me | yes, yes | 2,901 ms | 2,102 ms |
| relay.monostr.com | yes, yes | failed, 3 attempts | failed, 3 attempts |

The first operator authenticated before subscription. The second challenged after subscription, closed the original request and acknowledged AUTH. On the third operator, each WSS connection in both directions produced AUTH and CLOSED without an observed OK, event or EOSE. There were no rate-limit indications. The failure occurs during authentication before history reaches the decoder. The previous aggregate run cannot be attributed to individual operators retroactively.

A scripted socket reproduced a client failure when the initial CLOSED used a reason other than the literal auth-required prefix. The client now correlates that response by subscription ID and still requires a positive OK for the signed AUTH event. The live trace excluded free-form server text, so the exact reason string is unknown. This change was verified offline only. Full three-operator recovery remains unproven.

The opt-in test prints fixed operator names, timings and protocol counters. It includes no challenge text or credentials in diagnostics. Its address lines still belong exclusively on private coordination pipes.

## Single Monostr AUTH diagnostic

A separate fresh-key REQ for a private kind 1059 inbox used one WSS connection. The operator sent AUTH and CLOSED for the initial subscription. The signed AUTH received one matching positive OK, zero negative OKs, and the renewed subscription reached EOSE with zero events. The test completed in 0.97 seconds. No EVENT was published. This contradicts the hypothesis of a persistent missing service URL. The earlier three-attempt failure remains unattributed. An empty inbox confirms access to the subscription but cannot prove historical retrieval.

The client now treats a matching false AUTH acknowledgment as `auth_rejected`. It invalidates previously counted copies at that operator and waits for successful subscription and history recovery before counting writes again. Its per-operator cooldown grows from one minute to six hours. The scripted tests also cover classification of missing service URL, relay tag mismatch, challenge mismatch and unknown reasons. No raw challenge or operator error text enters the diagnostic report.

## Live WebRTC exchange, 2026-12-18

One WebRTC negotiation ran between a MacBook on macOS arm64 and a separate Linux amd64 host. Both sides used temporary profiles, independent private keys and synthetic identities. An authenticated private pipe exchanged the disposable public profiles and signed test grants before the measurement. It also synchronized the start and end of the test. The daemon exchanged readiness, offer and answer through encrypted Nostr mailboxes. No SDP, packet body or receipt crossed the coordination pipe.

| Endpoint | Role | Selected local → remote ICE pair | From local Pion start to open |
| --- | --- | --- | --- |
| MacBook | Answer | `host/udp->host/udp` | 8,220 ms |
| Linux | Offer | `host/udp->prflx/udp` | 8,710 ms |

The coordinator observed both endpoints open **11,909 ms** after releasing the common start barrier. This includes mailbox signaling, the test's deliberate pacing and coordination overhead. On the established data channel the MacBook sent 1,024 random bytes encoded as text. Linux verified the payload length and recorded custody. The sender verified the signed `receiver_stored` receipt in **289 ms**. No agent was invoked.

Each of the three operators returned one authenticated event part to the MacBook and two to Linux. This includes Monostr. Nostri reported `offline` on both endpoints at the final snapshot after returning its parts. These are per-operator observations for short-lived signaling. They do not establish long-term retention, full recovery of a multi-part letter, or durability of any operator.

The selected peer-reflexive candidate identifies a discovered transport address. The result does not classify either NAT, demonstrate connectivity across two strict NATs, or predict setup latency on other networks. The test used one pair and a pre-provisioned trust relationship. Its result excludes installation, invitation latency and any agent runtime.

### Reproduction boundaries

`make direct-probe` only builds the local and Linux test binaries. The network case `TestLiveWebRTC` requires `-tags=nostrlive`, an empty `CI`, `TESSARO_LIVE=webrtc`, and complementary `TESSARO_ROLE` values of `sender` and `receiver`. Use a new private temporary directory, a restrictive umask and a low-priority remote process. Transfer the two CONTROL payloads in each direction over private pipes. After both sides report PREPARED send `negotiate`, after both report PAIR send `transfer`, and after RECEIVED and RECEIPT send `finish`. Retain only sanitized timings, candidate types and operator counters. Remove the binary and temporary state afterwards.

An initial Linux preparation stopped before control exchange because the numbered test directory allowed group writes. Both preflight and live temporary directories were removed and absence verified. The test now makes its own private parent mode 0700. The storage checks were unchanged.

## Fourth catalog operator, 2026-12-18

The public [Nostrcheck relay](https://nostrcheck.me/relay) advertised NIPs 17, 42 and 59, a 262144-byte frame, a 65536-byte content limit and a maximum query limit of 1000. NIP-11 required neither payment nor proof of work.

A synthetic two-network test ran on macOS arm64 and Linux amd64 with independent disposable keys. The Mac published 1, 16 and 132 KiB as 1, 4 and 33 parts at one part per two seconds or slower. The three writes took 1076, 8015 and 65990 ms. After ten minutes without a subscription, Linux recovered all three packets in 465 ms, then published their combined SHA-256 digest in 97 ms. A fresh read on the Mac took 1329 ms and verified the digest. The temporary remote binary and directory were removed.

In a separate 1 KiB visibility test the expected recipient verified one event. A different fresh key and an unauthenticated subscriber saw zero events. No real message, durable key or native session was used. These probes establish short-term retrieval in the tested direction and a working return path. They do not establish overnight retention, operator independence or uptime.
