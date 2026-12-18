package daemon

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/direct"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
)

type directStub struct {
	other                   *directStub
	frames                  [][]byte
	ready, closed, answered bool
}

func (s *directStub) Local() string {
	return "v=0\r\na=fingerprint:sha-256 " + strings.Repeat("AB:", 31) + "AB\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=candidate:1 1 udp 1 8.8.8.8 10000 typ host\r\n"
}
func (s *directStub) Answer(sdp string) bool {
	if sdp != s.Local() || s.answered {
		return false
	}
	s.ready, s.other.ready, s.answered = true, true, true
	return true
}
func (s *directStub) Pair() string {
	if s.ready && !s.closed {
		return "srflx/udp->srflx/udp"
	}
	return ""
}
func (s *directStub) Send(b []byte) bool {
	if s.Pair() == "" {
		return false
	}
	s.other.frames = append(s.other.frames, bytes.Clone(b))
	return true
}
func (s *directStub) Read() [][]byte { f := s.frames; s.frames = nil; return f }
func (s *directStub) Close()         { s.closed = true }
func (s *directStub) Done() bool     { return s.closed }
func directPeers(t *testing.T) (*Daemon, *Daemon, *fake.Mail, *directStub, *directStub) {
	t.Helper()
	a, b, m := unorderedPair(t)
	if peerID(a.state.Chain) > peerID(b.state.Chain) {
		a, b = b, a
	}
	x, y := new(directStub), new(directStub)
	x.other, y.other = y, x
	a.newDirect = func(offer string, _ func()) direct.Endpoint {
		if offer != "" {
			t.Fatal("wrong role")
		}
		return x
	}
	b.newDirect = func(offer string, _ func()) direct.Endpoint {
		if offer != x.Local() {
			t.Fatal("bad offer")
		}
		return y
	}
	a.state.Peers[peerID(b.state.Chain)].LastSeenAt = unixNow()
	b.state.Peers[peerID(a.state.Chain)].LastSeenAt = unixNow()
	advertise(t, b, a)
	delete(b.heartbeatSent, peerID(a.state.Chain))
	return a, b, m, x, y
}
func connectDirect(t *testing.T, a, b *Daemon, m *fake.Mail) {
	t.Helper()
	ctx := t.Context()
	requireNoError(t, a.syncDirect(ctx))
	if len(m.Sent) != 1 || bytes.Contains(m.Sent[0].Body, []byte("fingerprint")) {
		t.Fatal("signal not encrypted")
	}
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.syncDirect(ctx))
	requireNoError(t, a.readMail(ctx))
	peers, err := a.peerList(ctx)
	if err != nil || len(peers) != 1 || peers[0].ICEPair != "srflx/udp->srflx/udp" {
		t.Fatal("pair evidence", err)
	}
}

type offlineMail struct{ *fake.Mail }

func (offlineMail) Read(context.Context, transport.Route) ([]transport.Frame, error) {
	return nil, errors.New("offline")
}

func TestDirectReceiptSurvivesMailboxLoss(t *testing.T) {
	a, b, m, x, _ := directPeers(t)
	ctx := t.Context()
	connectDirect(t, a, b, m)
	a.mail, b.mail = offlineMail{m}, offlineMail{m}
	m.Failure = errors.New("offline")
	id := mailLetter(t, a, b)
	if len(m.Sent) != 0 || len(x.other.frames) != 1 {
		t.Fatal("no direct packet")
	}
	requireNoError(t, b.Sync(ctx))
	requireNoError(t, a.Sync(ctx))
	requireNoError(t, b.Sync(ctx))
	r, err := a.db.Receipt(ctx, id)
	if err != nil || r.Stage != "receiver_stored" || len(a.state.Pending) != 0 || len(b.state.Pending) != 0 {
		t.Fatal(r.Stage, err, len(a.state.Pending), len(b.state.Pending))
	}
}

func TestDirectFallbackAndDedup(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		a, b, m, x, y := directPeers(t)
		ctx := t.Context()
		connectDirect(t, a, b, m)
		before := time.Now()
		id := mailLetter(t, a, b)
		order := a.state.Pending[id]
		if len(y.frames) != 1 || !order.Direct || order.Next < before.Add(time.Second).UnixMilli() {
			t.Fatal("receipt deadline")
		}
		if disconnect {
			x.Close()
		} else {
			requireNoError(t, a.flush(ctx))
			if len(m.Sent) != 0 {
				t.Fatal("early fallback")
			}
			order.Next = time.Now().Add(-time.Millisecond).UnixMilli()
			a.state.Pending[id] = order
		}
		requireNoError(t, a.flush(ctx))
		if len(m.Sent) != 1 || !bytes.Equal(m.Sent[0].Body, y.frames[0]) {
			t.Fatal("missing exact fallback")
		}
		requireNoError(t, b.syncDirect(ctx))
		requireNoError(t, b.readMail(ctx))
		items, err := b.db.ListInbox(ctx, 10)
		if err != nil || len(items) != 1 || items[0].MessageID != id || len(b.state.Pending) != 1 {
			t.Fatal("double custody", err)
		}
	}
}

func TestDirectSignalFences(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m, x, y := directPeers(t)
	ctx := t.Context()
	requireNoError(t, a.syncDirect(ctx))
	offer := m.Sent[0]
	packet, err := protocol.DecodePacket(offer.Body)
	requireNoError(t, err)
	packet.Ciphertext[0] ^= 1
	requireNoError(t, b.receive(ctx, packet, 0))
	bp := b.state.Peers[peerID(a.state.Chain)]
	if bp.path != nil {
		t.Fatal("tampered signal")
	}
	requireNoError(t, b.readMail(ctx))
	if bp.path == nil {
		t.Fatal("no answer")
	}
	ap := a.state.Peers[peerID(b.state.Chain)]
	wrong := directSignal{Generation: ap.ICEGeneration, Attempt: randomID(), Answer: true, SDP: y.Local()}
	reply, err := b.handshakePacketTTL(bp, handshake{Signal: &wrong}, signalTTL)
	requireNoError(t, err)
	requireNoError(t, a.receive(ctx, reply, 0))
	if x.answered {
		t.Fatal("cross-attempt answer")
	}
	bp.stopDirect()
	clockFrozen.Store(unixNow() + 30)
	m.Sent = append(m.Sent, offer)
	requireNoError(t, b.readMail(ctx))
	if bp.path != nil {
		t.Fatal("replayed offer")
	}
	clockFrozen.Store(unixNow() + signalTTL)
	bp.ICEGeneration = 0
	m.Sent = append(m.Sent, offer)
	requireNoError(t, b.readMail(ctx))
	if bp.path != nil {
		t.Fatal("expired offer")
	}
}

func TestDirectFirstMailAndRevoke(t *testing.T) {
	a, b, m, x, _ := directPeers(t)
	ctx := t.Context()
	id := mailLetter(t, a, b)
	if len(m.Sent) != 1 {
		t.Fatal("first data waited for ICE")
	}
	packet, err := protocol.DecodePacket(m.Sent[0].Body)
	if err != nil || packet.Header.MessageID != id {
		t.Fatal("first data not mailed")
	}
	m.Sent = nil
	connectDirect(t, a, b, m)
	g, err := a.incomingGrant(a.state.Peers[peerID(b.state.Chain)])
	requireNoError(t, err)
	_, err = a.revoke(ctx, g.GrantID)
	requireNoError(t, err)
	if !x.closed {
		t.Fatal("revoke left direct path open")
	}
}

func TestDirectRejectsSignalAfterDurableRevoke(t *testing.T) {
	a, b, _, _, _ := directPeers(t)
	ctx := t.Context()
	requireNoError(t, a.syncDirect(ctx))
	p := b.state.Peers[peerID(a.state.Chain)]
	g, err := b.incomingGrant(p)
	requireNoError(t, err)
	// Crash window after SQLite fenced the grant but before the journal flag.
	requireNoError(t, b.db.GrantRevokeLocal(ctx, g.GrantID, g.GrantEpoch, unixNow()))
	requireNoError(t, b.readMail(ctx))
	if p.path != nil || p.ICEGeneration != 0 {
		t.Fatal("revoked signal reached ICE")
	}
}

func TestDirectReconcilesAfterConnectAndRestart(t *testing.T) {
	a, b, m, _, _ := directPeers(t)
	ctx := t.Context()
	requireNoError(t, a.syncDirect(ctx))
	original := m.Sent[0]
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.syncDirect(ctx))
	requireNoError(t, a.readMail(ctx))
	id := peerID(b.state.Chain)
	a.heartbeatSent[id] = unixNow()
	requireNoError(t, a.syncDirect(ctx))
	if a.heartbeatSent[id] != 0 {
		t.Fatal("new channel deferred progress until the next heartbeat")
	}
	// The same signed offer from the overlapping archive survives in the
	// mailbox, but the receiver must remember accepting it across restart.
	dir := b.options.StateDir
	requireNoError(t, b.Close())
	restarted, err := Open(ctx, Options{StateDir: dir, MailOnly: true})
	requireNoError(t, err)
	defer func() { requireNoError(t, restarted.Close()) }()
	restarted.mail = m
	restarted.newDirect = func(string, func()) direct.Endpoint { t.Fatal("replayed offer restarted ICE"); return nil }
	m.Sent = append(m.Sent, original)
	requireNoError(t, restarted.readMail(ctx))
}
