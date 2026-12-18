package daemon

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/temirlankasen/tessaro/internal/codec"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/grant"
	"github.com/temirlankasen/tessaro/internal/invite"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

// An update replaces only the sender's receiving operators. The enclosing
// signed envelope still pins the recipient, both session epochs and grant.
type routeChange struct {
	Epoch     uint64 `json:"epoch"`
	Address   string `json:"address"`
	Operators string `json:"operators"`
	Ack       bool   `json:"ack"`
}

func codes(s string) string {
	if s == "" {
		return invite.Operators
	}
	return s
}
func (p *peerState) readRoute() transport.Route {
	r := p.Route
	r.Operators = p.ReadOperators
	if p.PreviousOperators != "" {
		r.Operators = ""
		for _, id := range nostrmail.CatalogCodes {
			if strings.ContainsRune(p.ReadOperators+p.PreviousOperators, id) {
				r.Operators += string(id)
			}
		}
	}
	return r
}

func (d *Daemon) routeCommand(ctx context.Context, r localipc.Request) (any, error) {
	p := d.state.Peers[r.Peer]
	if d.mail == nil || p == nil || !p.connected() || r.Capability != "" || !d.routeAuthorized(ctx, p) {
		return nil, fault.New(fault.ScopeDenied)
	}
	switch r.Method {
	case "routes.set":
		if !nostrmail.ValidOperators(r.Body) {
			return nil, fault.New(fault.InvalidEncoding)
		}
		if codes(p.ReadOperators) != r.Body {
			if p.PreviousOperators != "" || p.ReadEpoch >= protocol.MaxSafeInteger {
				return nil, fault.New(fault.Conflict)
			}
			p.PreviousOperators = codes(p.ReadOperators)
			p.ReadOperators = r.Body
			p.ReadEpoch = max(1, p.ReadEpoch) + 1
			p.nextUpdate = 0
			p.routeAttempts = 0
			if err := d.save(); err != nil {
				return nil, err
			}
			d.signal()
		}
	case "routes.export":
		return d.routeExport(p)
	case "routes.import":
		if err := d.routeImport(ctx, p, r.Body); err != nil {
			return nil, err
		}
	default:
		return nil, fault.New(fault.InvalidEncoding)
	}
	return map[string]any{"reading": codes(p.readRoute().Operators), "sending": codes(p.Route.Operators), "pending": p.PreviousOperators != ""}, nil
}

func (d *Daemon) routeAuthorized(ctx context.Context, p *peerState) bool {
	if !p.connected() || d.persistenceFailed {
		return false
	}
	in, err := d.incomingGrant(p)
	if err != nil {
		return false
	}
	out, _, err := d.outgoing(p)
	if err != nil {
		return false
	}
	active, err := d.db.ActivePair(ctx, in.GrantID, grant.Hash(p.Incoming), out.GrantID, grant.Hash(p.Outgoing))
	return err == nil && active
}

func (d *Daemon) routePacket(p *peerState, ack bool) (protocol.EncryptedPacket, error) {
	change := &routeChange{Epoch: p.ReadEpoch, Operators: p.ReadOperators, Address: nostrmail.Public(p.Route.Secret)}
	if ack {
		change = &routeChange{Epoch: p.WriteEpoch, Operators: p.Route.Operators, Address: p.Route.Remote, Ack: true}
	}
	if change.Epoch < 2 || !nostrmail.ValidOperators(change.Operators) || !nostrmail.Valid(change.Address) {
		return protocol.EncryptedPacket{}, fault.New(fault.InvalidEncoding)
	}
	return d.handshakePacket(p, handshake{Route: change})
}
func (d *Daemon) routeExport(p *peerState) (string, error) {
	packet, err := d.routePacket(p, false)
	if err != nil {
		return "", err
	}
	raw, err := codec.Canonical(packet)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (d *Daemon) routeImport(ctx context.Context, p *peerState, encoded string) error {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		return fault.New(fault.InvalidEncoding)
	}
	packet, err := protocol.DecodePacket(raw)
	if err != nil {
		return err
	}
	var m protocol.MessagePayload
	handled, err := d.openControl(ctx, p, packet, 0, &m, unixNow(), true)
	if err != nil {
		return err
	}
	if !handled {
		return invalidHandshake()
	}
	return nil
}

func (d *Daemon) acceptRoute(ctx context.Context, p *peerState, h handshake, m protocol.MessagePayload) error {
	u := h.Route
	h.Route = nil
	if h != (handshake{}) || !d.routeAuthorized(ctx, p) || m.GrantHash != grant.Hash(p.Incoming) || u.Epoch < 2 || u.Epoch > protocol.MaxSafeInteger || !nostrmail.ValidOperators(u.Operators) {
		return invalidHandshake()
	}
	if u.Ack {
		if u.Epoch != p.ReadEpoch || u.Operators != p.ReadOperators || u.Address != nostrmail.Public(p.Route.Secret) {
			return invalidHandshake()
		}
		if p.PreviousOperators == "" {
			return nil
		}
		p.PreviousOperators = ""
	} else {
		if u.Address != p.Route.Remote || u.Epoch < p.WriteEpoch || u.Epoch == p.WriteEpoch && u.Operators != p.Route.Operators {
			return invalidHandshake()
		}
		if u.Epoch > p.WriteEpoch {
			p.Route.Operators, p.WriteEpoch = u.Operators, u.Epoch
			idForPeer := peerID(p.Chain)
			for id, o := range d.state.Pending {
				if o.PeerID == idForPeer {
					o.Next, o.Copies, o.CopyHash = 0, 0, ""
					d.state.Pending[id] = o
				}
			}
		}
		p.RouteAck = true
	}
	if err := d.save(); err != nil {
		return err
	}
	d.signal()
	return nil
}

func (d *Daemon) syncRoutes(ctx context.Context) error {
	if d.mail == nil {
		return nil
	}
	for _, p := range d.state.Peers {
		if !p.RouteAck && (p.PreviousOperators == "" || p.nextUpdate > unixNow()) {
			continue
		}
		if !d.routeAuthorized(ctx, p) {
			continue
		}
		ack := p.RouteAck
		packet, err := d.routePacket(p, ack)
		if err != nil {
			return err
		}
		if !p.sendDirect(packet) {
			if _, err = d.publish(ctx, p, packet); err != nil {
				if retryCustody(err) {
					return err
				}
				continue
			}
		}
		if ack {
			p.RouteAck = false
			if err = d.save(); err != nil {
				return err
			}
		} else {
			p.nextUpdate = unixNow() + int64(refreshDelay(p.routeAttempts, 1).Seconds())
			p.routeAttempts = min(12, p.routeAttempts+1)
		}
	}
	return nil
}
