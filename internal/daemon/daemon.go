package daemon

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"sync"
	"time"

	"github.com/temirlankasen/tessaro/internal/claude"
	"github.com/temirlankasen/tessaro/internal/claudeipc"

	peercrypto "github.com/temirlankasen/tessaro/internal/crypto"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/identity"
	"github.com/temirlankasen/tessaro/internal/keystore"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/relayclient"
	"github.com/temirlankasen/tessaro/internal/store"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
	"github.com/temirlankasen/tessaro/internal/version"
)

// Daemon serializes owner operations with custody and the local onboarding journal.
type Daemon struct {
	mu                sync.Mutex
	opMu              sync.Mutex
	options           Options
	profileID         string
	state             clientState
	sealer            store.Sealer
	db                *store.Store
	relay             *relayclient.Client
	mail              transport.Mail
	newDirect         directFactory
	bot               botRuntime
	desktopNotice     func(context.Context) error
	key               *ecdh.PrivateKey
	cert              identity.SessionCertificate
	capabilities      map[string]capabilityBinding
	joinOrigins       joinOrigins
	stateLock         *localipc.StateLock
	closeOnce         sync.Once
	closeErr          error
	wake              chan struct{}
	cancel            context.CancelFunc
	verified          int64
	lastError         string
	persistenceFailed bool
	lastMaintenance   int64
	// lossGrace is floorGrace; isolated tests shorten it instead of waiting.
	lossGrace int64
	// In-memory retry times bound floor updates until the next restart.
	lossTried     map[string]int64
	log           *slog.Logger
	heartbeatSent map[string]int64
	// syncBudget bounds one relay sync; isolated tests shorten it. started
	// and failingSince let status say how long a helper or the relay is gone.
	syncBudget   time.Duration
	started      int64
	failingSince int64
	// relayStalled: the current sync's budget ran out during a relay request.
	relayStalled bool
	// helperLeftAt is when the last Claude helper closed its binding.
	helperLeftAt int64
	// latestVersion is a newer release seen by the daily lookup; tests inject updateSource.
	latestVersion            string
	updateChecked            int64
	updateSource             func(context.Context) (string, error)
	ackedThrough             int64
	notifyOnline             bool
	claudeBinding            *claude.Binding
	claudeCurrentProof       *claudeipc.NativeProcessProof
	claudeAttempt            *adapterEvent
	claudeNotice             *informNotice
	native                   NativeRuntime
	hookVerified             int64
	informOffer              *informOffer
	authoritySecretsIsolated bool
	authoritySecretsReason   string
	authorityKeyStore        keystore.Backend
	authorityKeyID           string
	limitRefusals            map[string]limitRefusal
}

// Open validates existing key continuity; it never replaces missing key material.
func Open(ctx context.Context, o Options) (_ *Daemon, result error) {
	stateLock, err := localipc.LockStateDir(o.StateDir, false)
	if err != nil {
		return nil, err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, stateLock.Close())
		}
	}()
	authority, err := openAuthorityKey(ctx, o.StateDir, o.KeyStore)
	if err != nil {
		return nil, err
	}
	sealer := authority.sealer
	state, err := loadState(o.StateDir, sealer)
	if err != nil {
		return nil, err
	}
	if o.DesktopOnly && (!state.Desktop || state.Label != DesktopSession || state.Orca != nil || state.Codex != nil || state.NativeSessionID != "" || state.RelayURL != MailboxProfile) {
		return nil, localipc.NewError("binding_mismatch", "needs_rebind")
	}
	renewed, err := renewChain(&state, unixNow(), 0)
	if err != nil {
		return nil, err
	}
	if renewed {
		if err = saveState(o.StateDir, sealer, state, false); err != nil {
			return nil, err
		}
	}
	if err = validatePeerState(state); err != nil {
		return nil, err
	}
	var client *relayclient.Client
	if state.RelayURL != MailboxProfile {
		client, err = relayclient.New(relayclient.Options{URL: state.RelayURL, Key: ed25519.NewKeyFromSeed(state.RoutingSeed), HTTPClient: o.HTTPClient, ExpectedRelayKey: state.PinnedRelayKey})
		if err != nil {
			return nil, err
		}
	}
	db, err := store.Open(ctx, filepath.Join(o.StateDir, "state.db"), store.Options{Sealer: sealer, RequireExistingSchema: true})
	if err != nil {
		return nil, err
	}
	key, err := ecdh.X25519().NewPrivateKey(state.EncryptionKey)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	cert, err := identity.VerifyChain(state.Chain, identity.RootFingerprint(state.Chain.RootPublicKey), unixNow())
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err = db.InstallSession(ctx, state.Chain, cert.IdentityID, unixNow()); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err = db.BindSession(ctx, cert.Binding, bindingContext(state)); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	d := &Daemon{options: o, profileID: ProfileID(o.StateDir, state.RelayURL), state: state, sealer: sealer, db: db, relay: client, key: key, cert: cert, capabilities: map[string]capabilityBinding{}, stateLock: stateLock, wake: make(chan struct{}, 1), lossGrace: floorGrace, heartbeatSent: map[string]int64{}, syncBudget: 20 * time.Second, started: unixNow()}
	d.native = o.Native
	if state.RelayURL == MailboxProfile {
		d.mail = nostrmail.New(d.signal)
		d.enableDirect()
	}
	d.authoritySecretsIsolated = authority.isolated
	d.authoritySecretsReason = authority.reason
	d.authorityKeyStore = authority.backend
	d.authorityKeyID = authority.id
	if err = db.RecoverInDoubt(ctx, unixNow()); err != nil {
		return nil, errors.Join(err, d.Close())
	}
	if err = d.refreshPeerRevocations(ctx); err != nil {
		return nil, errors.Join(err, d.Close())
	}
	return d, nil
}

// Close releases custody only after the caller has stopped sync/IPC workers.
func (d *Daemon) Close() error {
	d.closeOnce.Do(func() {
		if m, ok := d.mail.(interface{ Close() }); ok {
			m.Close()
		}
		d.mu.Lock()
		d.wipeOwnerInvites()
		for _, p := range d.state.Peers {
			p.stopDirect()
		}
		d.mu.Unlock()
		if closer, ok := d.native.(interface{ Close() error }); ok {
			d.closeErr = closer.Close()
		}
		d.closeErr = errors.Join(d.closeErr, d.db.Close(), d.stateLock.Close())
	})
	return d.closeErr
}

// Run owns the selected profile’s IPC lock through shutdown.
func Run(ctx context.Context, o Options) (result error) {
	if o.RuntimeDir == "" {
		dir, err := runtimeForState(o.StateDir)
		o.RuntimeDir = dir
		if err != nil {
			return err
		}
	}
	server, err := localipc.Listen(o.RuntimeDir)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, server.Close())
	}()
	d, err := Open(ctx, o)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, d.Close())
	}()
	var logCloser io.Closer
	d.log, logCloser = openLog(o.StateDir)
	defer func() {
		d.logger().Info("daemon stopped")
		result = errors.Join(result, logCloser.Close())
	}()
	d.logger().Info("daemon started", "version", version.Version, "relay", d.state.RelayURL, "profile", shortID(ProfileID(o.StateDir, d.state.RelayURL)), "certificate_expires_at", d.cert.ExpiresAt)
	pointer, err := publishRuntimePointer(o.StateDir, o.RuntimeDir)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, pointer.Close())
	}()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.cancel = cancel
	done := make(chan struct{})
	go func() { defer close(done); d.loop(runCtx) }()
	err = server.Serve(runCtx, d.Dispatch)
	cancel()
	<-done
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (d *Daemon) loop(ctx context.Context) {
	notifyDone := make(chan struct{})
	go func() {
		defer close(notifyDone)
		d.notifyLoop(ctx)
	}()
	defer func() { <-notifyDone }()
	timer := time.NewTimer(0)
	defer timer.Stop()
	backoff := time.Second
	var retryAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.wake:
			if time.Now().Before(retryAt) && !d.hasDirect() {
				continue
			}
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, d.syncBudget)
		err := d.Sync(callCtx)
		timedOut := ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded)
		cancel()
		d.mu.Lock()
		code := d.syncFailureCode(err, timedOut)
		// Transitions only: a relay outage must not fill the log every tick.
		if err != nil && code != d.lastError {
			d.logger().Warn("sync failed", "code", code)
		} else if err == nil && d.lastError != "" {
			d.logger().Info("sync recovered")
		}
		if err != nil {
			if d.lastError == "" {
				d.failingSince = unixNow()
			}
			d.lastError = code
		} else {
			d.verified = unixNow()
			d.lastError, d.failingSince = "", 0
		}
		pending := d.activeInvites() > 0 || d.activeJoins() > 0
		var soon time.Duration
		if d.mail != nil {
			for _, o := range d.state.Pending {
				wait := time.Until(time.UnixMilli(o.Next))
				if wait > 0 && (soon == 0 || wait < soon) {
					soon = wait
				}
			}
		}
		d.mu.Unlock()
		interval := 10 * time.Second
		if err != nil {
			interval = backoff
			backoff = min(30*time.Second, backoff*2)
			retryAt = time.Now().Add(interval)
		} else {
			backoff = time.Second
			retryAt = time.Time{}
			if pending {
				interval = 2 * time.Second
			}
		}
		if soon > 0 {
			interval = min(interval, soon)
		}
		timer.Reset(interval)
	}
}

func (d *Daemon) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}
func (d *Daemon) save() error {
	if r := d.state.Reserved; r != nil {
		if r.RevokeGrant != "" {
			maps.Copy(d.state.Pending, r.Orders)
		} else if len(r.NativeBatch) == 0 {
			o := outboundOrder{PeerID: r.PeerID, SenderSeq: r.Message.SenderSeq, Expires: r.Packet.Header.ExpiresAt, Control: r.Message.Kind == protocol.Receipt}
			if r.Inbound != nil {
				o.ReceiptFor = r.Inbound.Header.MessageID
			}
			d.state.Pending[r.Packet.Header.MessageID] = o
		}
	}
	err := saveState(d.options.StateDir, d.sealer, d.state, false)
	if err != nil {
		d.persistenceFailed = true
	}
	return err
}
func (d *Daemon) mailbox() string { return peercrypto.Digest(d.routingPublic()) }
func (d *Daemon) routingPublic() []byte {
	return ed25519.NewKeyFromSeed(d.state.RoutingSeed)[ed25519.SeedSize:]
}
func (d *Daemon) signingKey() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(d.state.SigningSeed) }
func publicKey(key []byte) string                { return base64.RawURLEncoding.EncodeToString(key) }
func routeMailbox(key []byte) string             { return peercrypto.Digest(key) }
func routePermit(key []byte) string              { return peercrypto.Digest(key) }
func equalBytes(a, b []byte) bool                { return bytes.Equal(a, b) }
func validLabel(s string) bool {
	return len(s) > 0 && len(s) <= 128 && bytes.IndexFunc([]byte(s), func(r rune) bool { return r < 32 || r == 127 }) < 0
}
func mustCertificate(s clientState) identity.SessionCertificate {
	cert, err := identity.VerifyChain(s.Chain, identity.RootFingerprint(s.Chain.RootPublicKey), unixNow())
	if err != nil {
		panic("invalid newly issued identity")
	}
	return cert
}

func statusFor(s clientState, state string, verified int64, lastError string) Status {
	status := Status{State: state, Binding: bindingLabel(s), Session: s.Label, Fingerprint: identity.RootFingerprint(s.Chain.RootPublicKey), RoutingKey: publicKey(ed25519.NewKeyFromSeed(s.RoutingSeed)[32:]), SupportedScopes: []string{"coauthor"}, LastVerifiedAt: verified, LastError: lastError,
		Capabilities: Capabilities{E2E: true, ReceiptStages: []string{"sender_stored", "relay_stored", "receiver_stored"}},
		Warning:      "Explicit test session; native session binding and adapters arrive in M3/M4. Coauthor is strong trust with the receiving agent's normal capabilities, not a sandbox. Peer text can influence later owner turns. URL fragments appear in pasted transcripts."}
	if s.RelayURL == MailboxProfile {
		status.Capabilities.ReceiptStages = []string{"sender_stored", "receiver_stored"}
	}
	if s.Codex != nil {
		status.NativeThread = s.Codex.ThreadID
		status.Warning = "Codex shared-daemon binding; run status to probe active capabilities. Coauthor is strong trust with normal receiving-agent capabilities, not a sandbox. Peer text can influence later owner turns."
	}
	for _, i := range s.Issued {
		if i.Failure != "" {
			status.OnboardingErrors = append(status.OnboardingErrors, i.Failure)
		}
	}
	for _, j := range s.Joining {
		if j.Failure != "" {
			status.OnboardingErrors = append(status.OnboardingErrors, j.Failure)
		}
	}
	detailConnector(s, &status)
	return status
}

func safeCode(err error) string {
	if e, ok := errors.AsType[*fault.Error](err); ok {
		return string(e.Code)
	}
	if e, ok := errors.AsType[*localipc.Error](err); ok {
		return e.Code
	}
	if e, ok := errors.AsType[*relayclient.Error](err); ok {
		return e.Code
	}
	return "transport_unavailable"
}
