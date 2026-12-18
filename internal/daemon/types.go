// Package daemon connects explicit sessions to durable encrypted custody and
// qualified native adapters, keeping storage separate from model receipt.
package daemon

import (
	"crypto/ed25519"
	"github.com/temirlankasen/tessaro/internal/adapters/codex"
	"github.com/temirlankasen/tessaro/internal/adapters/orca"
	"github.com/temirlankasen/tessaro/internal/transport"
	"net/http"

	"github.com/temirlankasen/tessaro/internal/grant"
	"github.com/temirlankasen/tessaro/internal/identity"
	"github.com/temirlankasen/tessaro/internal/invite"
	"github.com/temirlankasen/tessaro/internal/keystore"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/runtimepolicy"
)

// InitOptions requires an explicit storage policy and an owner-selected test label.
type InitOptions struct {
	Desktop                          bool
	Orca                             *orca.Binding
	StateDir, RelayURL, SessionLabel string
	ConfigPath                       string
	FilePermissions                  bool
	KeyStore                         keystore.Backend
	PinnedRelayKey                   string
	// RoutingKey is an optional locally provisioned routing identity, never an IPC argument.
	RoutingKey    ed25519.PrivateKey
	CodexThreadID string
	Native        NativeRuntime
}

// Options selects local storage and IPC. RuntimeDir overrides are for isolated tests;
// normal CLI operation derives the runtime directory from the selected state.
type Options struct {
	DesktopOnly          bool
	DesktopNotify        bool
	MailOnly             bool
	StateDir, RuntimeDir string
	ConfigPath           string
	HTTPClient           *http.Client
	Native               NativeRuntime
	KeyStore             keystore.Backend
}

// Capabilities distinguishes encrypted custody from native runtime integration.
type Capabilities struct {
	E2E                      bool     `json:"e2e"`
	AttachExisting           bool     `json:"attach_existing"`
	WakeIdle                 bool     `json:"wake_idle"`
	BoundaryDelivery         bool     `json:"boundary_delivery"`
	InformBoundary           bool     `json:"inform_boundary"`
	AuthoritySecretsIsolated bool     `json:"authority_secrets_isolated"`
	ReceiptStages            []string `json:"receipt_stages"`
}

// Status distinguishes preview bindings, native probes and observed hook activation.
type Status struct {
	ProfileID        string                     `json:"profile_id,omitempty"`
	TessaroVersion   string                     `json:"tessaro_version,omitempty"`
	RuntimePolicy    *runtimepolicy.Report      `json:"runtime_policy,omitempty"`
	OwnerInvitations []localipc.OwnerInvitation `json:"owner_invitations,omitempty"`
	RuntimeVersion   string                     `json:"runtime_version,omitempty"`
	Provider         string                     `json:"provider,omitempty"`
	State            string                     `json:"state"`
	Binding          string                     `json:"binding"`
	Session          string                     `json:"session"`
	Fingerprint      string                     `json:"fingerprint"`
	RoutingKey       string                     `json:"routing_key"`
	SupportedScopes  []string                   `json:"supported_scopes"`
	Capabilities     Capabilities               `json:"capabilities"`
	LastVerifiedAt   int64                      `json:"last_verified_at"`
	LastError        string                     `json:"last_error,omitempty"`
	Warning          string                     `json:"warning"`
	Notifications    string                     `json:"notifications"`
	NativeThread     string                     `json:"native_thread,omitempty"`
	AdapterReason    string                     `json:"adapter_reason,omitempty"`
	InformPending    int                        `json:"inform_pending"`
	InformBoundary   string                     `json:"inform_boundary,omitempty"`
	OnboardingErrors []string                   `json:"onboarding_errors,omitempty"`
	// The fields below answer the questions an owner asks when a link stalls:
	// what expires when, is the prompt hook seeing pasted links, which
	// delivery is uncertain, and what to do about each of them.
	RelayURL             string   `json:"relay_url,omitempty"`
	CertificateNotBefore int64    `json:"certificate_not_before,omitempty"`
	CertificateExpiresAt int64    `json:"certificate_expires_at,omitempty"`
	OwnerInvitationHook  string   `json:"owner_invitation_hook,omitempty"`
	InDoubt              []string `json:"in_doubt,omitempty"`
	DeliveryPaused       bool     `json:"delivery_paused,omitempty"`
	LatestVersion        string   `json:"latest_version,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
	Summary              string   `json:"summary,omitempty"`
}

// Peer is the exact attached remote session, never a discovery result.
type Peer struct {
	Direct           string            `json:"direct,omitempty"`
	ReadOperators    string            `json:"read_operators,omitempty"`
	WriteOperators   string            `json:"write_operators,omitempty"`
	RoutePending     bool              `json:"route_pending,omitempty"`
	ICEPair          string            `json:"ice_pair,omitempty"`
	OperatorFailures map[string]string `json:"operator_failures,omitempty"`
	MissingSequence  uint64            `json:"missing_sequence,omitempty"`
	OperatorCopies   map[string]int    `json:"operator_copies,omitempty"`
	ID               string            `json:"id"`
	Fingerprint      string            `json:"fingerprint"`
	State            string            `json:"state"`
	Scope            string            `json:"scope"`
	ExpiresAt        int64             `json:"expires_at"`
	// LinkExpiresAt is when the peer's grant to this session lapses unless
	// renewed by use; ExpiresAt above is the peer's certificate.
	LinkExpiresAt int64 `json:"link_expires_at,omitempty"`
	// LastSeenAt is the last packet from the peer's daemon; Presence is
	// online, offline or unknown (a peer older than 0.2.0 sends no heartbeat).
	LastSeenAt  int64  `json:"last_seen_at,omitempty"`
	Presence    string `json:"presence"`
	PeerVersion string `json:"peer_version,omitempty"`
	// WaitingOnRelay counts own messages without a confirmation and with none
	// confirmed after them. PassedOver counts those with a later one confirmed:
	// their outcome is unknown, they may have run.
	WaitingOnRelay  int   `json:"waiting_on_relay"`
	WaitingSince    int64 `json:"waiting_since,omitempty"`
	PassedOver      int   `json:"passed_over,omitempty"`
	PassedOverSince int64 `json:"passed_over_since,omitempty"`
	// HeldByLimit counts this peer's messages stored here until a window of the
	// grant this session issued frees; RefusedByLimit those a grant limit
	// or a full queue consumed since the daemon started.
	HeldByLimit    int   `json:"held_by_limit,omitempty"`
	RefusedByLimit int   `json:"refused_by_limit,omitempty"`
	RefusedAt      int64 `json:"refused_at,omitempty"`
	// limits are the ceilings of that grant, for the warning's text.
	limits grant.Limits
}

// InboxPage exposes continuation rather than silently hiding retained messages.
type InboxPage struct {
	Messages   []InboxMessage `json:"messages"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

// InboxMessage is literal local custody; routing is not native input evidence.
type InboxMessage struct {
	MessageID string `json:"message_id"`
	Peer      string `json:"peer"`
	BodyUTF8  string `json:"body_utf8"`
	Routing   string `json:"routing"`
	State     string `json:"state"`
	Stage     string `json:"stage"`
}

type peerState struct {
	MailOnly                    bool   `json:"mail_only,omitempty"`
	BotChat                     string `json:"bot_chat,omitempty"`
	routeAttempts               int
	ReadOperators               string `json:"read_operators,omitempty"`
	PreviousOperators           string `json:"previous_operators,omitempty"`
	ReadEpoch                   uint64 `json:"read_epoch,omitempty"`
	WriteEpoch                  uint64 `json:"write_epoch,omitempty"`
	RouteAck                    bool   `json:"route_ack,omitempty"`
	nextUpdate                  int64
	ICEGeneration               uint64 `json:"ice_generation,omitempty"`
	path                        *directPath
	ICEAfter                    int64 `json:"ice_after,omitempty"`
	ICEFailures                 int   `json:"ice_failures,omitempty"`
	directUntil, directObserved int64
	RemoteThrough               uint64          `json:"remote_through,omitempty"`
	RemoteSent                  uint64          `json:"remote_sent,omitempty"`
	Route                       transport.Route `json:"route"`
	Chain                       identity.Chain  `json:"chain"`
	RoutingKey                  []byte          `json:"routing_key"`
	Incoming                    string          `json:"incoming"`
	Outgoing                    string          `json:"outgoing"`
	Revoked                     bool            `json:"revoked"`
	IncomingRevoked             bool            `json:"incoming_revoked"`
	RevokeRoutePending          bool            `json:"revoke_route_pending"`
	SequenceBlocked             bool            `json:"sequence_blocked"`
	NotificationsUnavailable    bool            `json:"notifications_unavailable"`
	HelloSent                   bool            `json:"hello_sent"`
	HelloReceived               bool            `json:"hello_received"`
	// PermitEpoch is the relay route epoch of this link; zero is the original 1.
	PermitEpoch int64 `json:"permit_epoch,omitempty"`
	// PriorIncoming and PriorOutgoing are the grants the current ones renewed.
	// Packets sealed under them stay valid until they expire.
	PriorIncoming string `json:"prior_incoming,omitempty"`
	PriorOutgoing string `json:"prior_outgoing,omitempty"`
	// Update is a built link update awaiting relay custody. A retry resends the
	// same packet, so the relay deduplicates it.
	Update *protocol.EncryptedPacket `json:"update,omitempty"`
	// UpdatedAt is when an update last reached relay custody.
	UpdatedAt int64 `json:"updated_at,omitempty"`
	// Floor is the highest own sequence announced to the peer as lost.
	Floor uint64 `json:"floor,omitempty"`
	// LastSeenAt and PeerVersion come from the peer's packets and heartbeats.
	LastSeenAt  int64  `json:"last_seen_at,omitempty"`
	PeerVersion string `json:"peer_version,omitempty"`
}

type issuedInvite struct {
	MailOnly        bool   `json:"mail_only,omitempty"`
	Attempts        int    `json:"attempts,omitempty"`
	BootstrapSecret string `json:"bootstrap_secret,omitempty"`
	PairSecret      string `json:"pair_secret,omitempty"`
	nextSend        int64
	// Runtime scheduling and ACK confirmation never enter the sealed journal.
	publication  invitePublication
	Failure      string                    `json:"failure,omitempty"`
	Terminal     bool                      `json:"terminal"`
	URL          string                    `json:"url"`
	Descriptor   invite.Descriptor         `json:"descriptor"`
	Packet       invite.Packet             `json:"packet"`
	Claim        *invite.Claim             `json:"claim,omitempty"`
	ClaimDigest  string                    `json:"claim_digest,omitempty"`
	ForwardGrant string                    `json:"forward_grant,omitempty"`
	Response     *protocol.EncryptedPacket `json:"response,omitempty"`
	Sent         bool                      `json:"sent"`
}

type joiningInvite struct {
	MailOnly       bool   `json:"mail_only,omitempty"`
	Attempts       int    `json:"attempts,omitempty"`
	Temporary      string `json:"temporary,omitempty"`
	Proof          string `json:"proof,omitempty"`
	Nonce          string `json:"nonce,omitempty"`
	NativeProof    bool   `json:"native_proof,omitempty"`
	capability     string
	nextSend       int64
	URLDigest      string                    `json:"url_digest,omitempty"`
	Failure        string                    `json:"failure,omitempty"`
	Terminal       bool                      `json:"terminal"`
	URL            string                    `json:"url"`
	Descriptor     invite.Descriptor         `json:"descriptor"`
	Claim          invite.Claim              `json:"claim"`
	Packet         invite.ClaimPacket        `json:"packet"`
	Claimed        bool                      `json:"claimed"`
	Enrolled       bool                      `json:"enrolled"`
	Complete       bool                      `json:"complete"`
	ResponseID     string                    `json:"response_id,omitempty"`
	ResponseDigest string                    `json:"response_digest,omitempty"`
	Ack            *protocol.EncryptedPacket `json:"ack,omitempty"`
	AckSent        bool                      `json:"ack_sent"`
}

// The sealed journal holds keys and onboarding decisions, not a second message DB.
// Message bodies and retry ciphertext live exclusively in M1b's queues.
type clientState struct {
	Desktop         bool                      `json:"desktop,omitempty"`
	Orca            *orca.Binding             `json:"orca,omitempty"`
	NoticeIntent    string                    `json:"notice_intent,omitempty"`
	ClaudeProject   string                    `json:"claude_project,omitempty"`
	NativeSessionID string                    `json:"native_session_id,omitempty"`
	Version         int                       `json:"version"`
	RelayURL        string                    `json:"relay_url"`
	PinnedRelayKey  string                    `json:"pinned_relay_key,omitempty"`
	Label           string                    `json:"label"`
	RootSeed        []byte                    `json:"root_seed"`
	DeviceSeed      []byte                    `json:"device_seed"`
	SigningSeed     []byte                    `json:"signing_seed"`
	EncryptionKey   []byte                    `json:"encryption_key"`
	RoutingSeed     []byte                    `json:"routing_seed"`
	Chain           identity.Chain            `json:"chain"`
	Peers           map[string]*peerState     `json:"peers"`
	Issued          map[string]*issuedInvite  `json:"issued"`
	Joining         map[string]*joiningInvite `json:"joining"`
	Sequences       map[string]uint64         `json:"sequences"`
	Pending         map[string]outboundOrder  `json:"pending"`
	Enrolled        bool                      `json:"enrolled"`
	// Reserved retains a sequence and its exact packet until queue commit succeeds.
	Reserved *reservedPacket `json:"reserved,omitempty"`
	Codex    *codex.Binding  `json:"codex,omitempty"`
}

type reservedPacket struct {
	PeerID     string                    `json:"peer_id"`
	Message    protocol.MessagePayload   `json:"message"`
	Packet     protocol.EncryptedPacket  `json:"packet"`
	Inbound    *protocol.EncryptedPacket `json:"inbound,omitempty"`
	MailboxSeq uint64                    `json:"mailbox_seq,omitempty"`
	// InboundGrant is the incoming grant that admitted Inbound.
	InboundGrant    string                              `json:"inbound_grant,omitempty"`
	RevokeGrant     string                              `json:"revoke_grant,omitempty"`
	Revocations     map[string]protocol.EncryptedPacket `json:"revocations,omitempty"`
	NoNotifications bool                                `json:"no_notifications"`
	Orders          map[string]outboundOrder            `json:"orders,omitempty"`
	NativeBatch     []reservedPacket                    `json:"native_batch,omitempty"`
}

type outboundOrder struct {
	CopyHash   string `json:"copy_hash,omitempty"`
	Direct     bool   `json:"direct,omitempty"`
	Next       int64  `json:"next,omitempty"`
	Expires    int64  `json:"expires,omitempty"`
	Copies     int    `json:"copies,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
	Control    bool   `json:"control,omitempty"`
	ReceiptFor string `json:"receipt_for,omitempty"`
	PeerID     string `json:"peer_id"`
	SenderSeq  uint64 `json:"sender_seq"`
}
