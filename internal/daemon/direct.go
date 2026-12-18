package daemon

import (
	"context"
	"os"
	"time"

	"github.com/temirlankasen/tessaro/internal/codec"
	"github.com/temirlankasen/tessaro/internal/grant"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport/direct"
)

const signalTTL int64 = 120

// The enclosing signed GrantUpdate binds both session epochs, both routes,
// the recipient-issued grant and the deadline. SDP includes the DTLS pin.
type directSignal struct {
	Attempt    string `json:"attempt"`
	Generation uint64 `json:"generation"`
	Answer     bool   `json:"answer"`
	SDP        string `json:"sdp"`
}
type directFactory func(string, func()) direct.Endpoint
type directPath struct {
	endpoint                     direct.Endpoint
	attempt                      string
	answer                       bool
	signaled, recorded, answered bool
	deadline                     int64
}

func (d *Daemon) enableDirect() {
	if !d.options.MailOnly && os.Getenv("TESSARO_MAIL_ONLY") != "1" {
		d.newDirect = direct.Start
	}
}

func (p *peerState) stopDirect() {
	if p.path != nil {
		p.path.endpoint.Close()
		p.path = nil
	}
}
func (p *peerState) pair() string {
	if p.MailOnly || p.path == nil || !p.connected() {
		return ""
	}
	return p.path.endpoint.Pair()
}
func (d *Daemon) hasDirect() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.state.Peers {
		if p.pair() != "" {
			return true
		}
	}
	return false
}
func (d *Daemon) directEligible(ctx context.Context, p *peerState) bool {
	if p.MailOnly || d.mail == nil || d.newDirect == nil || !p.connected() || p.Route.Remote == "" || p.SequenceBlocked || d.persistenceFailed {
		return false
	}
	g, _, err := d.outgoing(p)
	if err != nil || g.Scope != grant.Coauthor {
		return false
	}
	incoming, err := d.incomingGrant(p)
	if err != nil || incoming.Scope != grant.Coauthor {
		return false
	}
	active, err := d.db.ActivePair(ctx, incoming.GrantID, grant.Hash(p.Incoming), g.GrantID, grant.Hash(p.Outgoing))
	return err == nil && active
}
func (d *Daemon) directRoom() bool {
	active := 0
	for _, p := range d.state.Peers {
		if p.path != nil {
			active++
		}
	}
	return active < 16
}

// Only the smaller session hash offers. A persisted high-water mark fences
// replay across restarts; the nonce additionally binds the answer to this PC.
func (d *Daemon) acceptSignal(ctx context.Context, p *peerState, m protocol.MessagePayload, h handshake, now int64) error {
	s := h.Signal
	h.Signal = nil
	if h != (handshake{}) || s == nil || !d.directEligible(ctx, p) || m.GrantHash != grant.Hash(p.Incoming) ||
		m.ExpiresAt-m.CreatedAt > signalTTL || !protocol.ValidID(s.Attempt) || s.Generation == 0 || s.Generation > protocol.MaxSafeInteger || !direct.Valid(s.SDP) {
		return invalidHandshake()
	}
	offerer := peerID(d.state.Chain) < peerID(p.Chain)
	if s.Answer != offerer {
		return invalidHandshake()
	}
	if s.Answer {
		if p.path == nil || !p.path.signaled || p.path.deadline <= now || p.ICEGeneration != s.Generation || s.Attempt != p.path.attempt {
			return invalidHandshake()
		}
		if p.path.answered {
			return nil
		}
		if !p.path.endpoint.Answer(s.SDP) {
			return invalidHandshake()
		}
		p.path.answered = true
		return nil
	}
	if s.Generation <= p.ICEGeneration {
		return nil
	}
	if now < p.ICEAfter || p.pair() != "" || p.path == nil && !d.directRoom() {
		return invalidHandshake()
	}
	p.ICEGeneration = s.Generation
	p.reserveICE(now)
	if err := d.save(); err != nil {
		return err
	}
	p.stopDirect()
	p.path = &directPath{endpoint: d.newDirect(s.SDP, d.signal), attempt: s.Attempt, answer: true, deadline: m.ExpiresAt}
	return nil
}

// Reserve the retry interval before gathering so a restart cannot erase
// a failed attempt. Both sides budget at most five attempts in hour one.
func (p *peerState) reserveICE(now int64) {
	p.ICEAfter = now + min(3600, int64(120)<<min(max(0, p.ICEFailures), 5))
	p.ICEFailures = min(6, p.ICEFailures+1)
}

func (d *Daemon) syncDirect(ctx context.Context) error {
	if d.newDirect == nil {
		return nil
	}
	now := unixNow()
	for id, p := range d.state.Peers {
		if !d.directEligible(ctx, p) {
			p.stopDirect()
			continue
		}
		if p.path != nil && (p.path.endpoint.Done() || p.pair() == "" && p.path.deadline <= now) {
			p.stopDirect()
			p.ICEAfter = max(p.ICEAfter, now+5)
		}
		if p.path == nil {
			if peerID(d.state.Chain) >= id || p.ICEAfter > now || p.directUntil <= now || !d.directRoom() || p.ICEGeneration >= protocol.MaxSafeInteger {
				continue
			}
			p.ICEGeneration++
			p.reserveICE(now)
			if err := d.save(); err != nil {
				return err
			}
			p.path = &directPath{endpoint: d.newDirect("", d.signal), attempt: randomID(), deadline: now + signalTTL}
		}
		path := p.path
		if !path.signaled && path.endpoint.Local() != "" {
			msg := &directSignal{Attempt: path.attempt, Generation: p.ICEGeneration, Answer: path.answer, SDP: path.endpoint.Local()}
			if !direct.Valid(msg.SDP) || path.deadline <= now {
				p.stopDirect()
				continue
			}
			packet, err := d.handshakePacketAt(p, handshake{Signal: msg}, path.deadline-now, now)
			if err != nil {
				p.stopDirect()
				continue
			}
			if err = d.publishSignal(ctx, p, packet); err == nil {
				path.signaled = true
			}
		}
		pair := p.pair()
		if pair == "" {
			continue
		}
		if !path.recorded {
			p.ICEAfter, p.ICEFailures = 0, 0
			if err := d.save(); err != nil {
				return err
			}
			d.logger().Info("direct channel established", "peer", shortID(id), "ice_pair", pair)
			// Reconcile the last signed sequence even if a mailbox heartbeat
			// was emitted just before ICE completed.
			delete(d.heartbeatSent, id)
			path.recorded = true
		}
		for _, raw := range path.endpoint.Read() {
			if !p.connected() || p.path != path {
				break
			}
			packet, err := protocol.DecodePacket(raw)
			if err != nil || packet.Header.RoutePermitID != routePermit(p.RoutingKey) {
				continue
			}
			if err = d.receive(ctx, packet, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *peerState) sendDirect(packet protocol.EncryptedPacket) bool {
	if p.pair() == "" || packet.Header.DstMailbox != routeMailbox(p.RoutingKey) || packet.Header.ExpiresAt <= unixNow() {
		return false
	}
	raw, err := codec.Canonical(packet)
	return err == nil && p.path.endpoint.Send(raw)
}

// A successful enqueue is not an acknowledgment. The next flush reads the
// same outbox row after one second unless signed peer evidence retired it.
func (d *Daemon) tryDirect(ctx context.Context, o outboundOrder, packet protocol.EncryptedPacket) bool {
	p := d.state.Peers[o.PeerID]
	if o.Direct || o.Next != 0 && o.Attempts == 0 || p == nil || p.pair() == "" || !d.directEligible(ctx, p) || !p.sendDirect(packet) {
		return false
	}
	o.Direct = true
	o.Next = time.Now().Add(time.Second).UnixMilli()
	d.state.Pending[packet.Header.MessageID] = o
	return true
}
