package daemon

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/temirlankasen/tessaro/internal/codec"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/relayclient"
	"github.com/temirlankasen/tessaro/internal/transport"
)

func (d *Daemon) publish(ctx context.Context, p *peerState, packet protocol.EncryptedPacket) (int, error) {
	if d.mail == nil {
		_, err := relayCall(ctx, d, func() (relayclient.Receipt, error) { return d.relay.Send(ctx, packet) })
		return 0, err
	}
	if p == nil || p.Route.Remote == "" || packet.Header.DstMailbox != routeMailbox(p.RoutingKey) {
		return 0, fault.New(fault.AudienceMismatch)
	}
	data, err := codec.Canonical(packet)
	if err != nil {
		return 0, err
	}
	route := p.Route
	order, pending := d.state.Pending[packet.Header.MessageID]
	if order.Next == 0 && order.Attempts > 0 {
		if retry, ok := d.mail.(interface{ Requested(transport.Route, []byte) }); ok {
			retry.Requested(route, data)
		}
	}
	return d.publishMail(ctx, route, data, order.Control || !pending)
}

func (d *Daemon) publishMail(ctx context.Context, route transport.Route, data []byte, control bool) (int, error) {
	if control {
		if priority, ok := d.mail.(interface {
			PublishControl(context.Context, transport.Route, []byte) (int, error)
		}); ok {
			return relayCall(ctx, d, func() (int, error) { return priority.PublishControl(ctx, route, data) })
		}
	}
	return relayCall(ctx, d, func() (int, error) { return d.mail.Publish(ctx, route, data) })
}

func (d *Daemon) publishSignal(ctx context.Context, p *peerState, packet protocol.EncryptedPacket) error {
	data, err := codec.Canonical(packet)
	if err != nil {
		return err
	}
	if mail, ok := d.mail.(interface {
		PublishSignal(context.Context, transport.Route, []byte, int64) (int, error)
	}); ok {
		route := p.Route
		_, err = relayCall(ctx, d, func() (int, error) { return mail.PublishSignal(ctx, route, data, packet.Header.ExpiresAt) })
	} else {
		_, err = d.publishMail(ctx, p.Route, data, false)
	}
	return err
}

func (d *Daemon) readMail(ctx context.Context) error {
	var failed error
	for _, peer := range d.state.Peers {
		route := peer.readRoute()
		if route.Remote == "" || peer.IncomingRevoked {
			continue
		}
		frames, err := relayCall(ctx, d, func() ([]transport.Frame, error) { return d.mail.Read(ctx, route) })
		if peer.pair() == "" {
			failed = errors.Join(failed, err)
		}
		seen := make(map[[32]byte]bool)
		for _, frame := range frames {
			if frame.Author != route.Remote {
				continue
			}
			sum := sha256.Sum256(frame.Body)
			if seen[sum] {
				continue
			}
			seen[sum] = true
			packet, decodeErr := protocol.DecodePacket(frame.Body)
			if decodeErr != nil || packet.Header.RoutePermitID != routePermit(peer.RoutingKey) {
				continue
			}
			if err = d.receive(ctx, packet, 0); err != nil {
				return err
			}
		}
	}
	return failed
}

func (d *Daemon) replayResponse(ctx context.Context, p *peerState, grantID, id string, raw []byte) error {
	if p.IncomingRevoked || p.Revoked {
		return nil
	}
	data, err := d.db.ConfirmedResponse(ctx, grantID, id, raw, unixNow())
	if err != nil || len(data) == 0 {
		return err
	}
	packet, err := protocol.DecodePacket(data)
	if err != nil {
		return err
	}
	if retry, ok := d.mail.(interface{ Requested(transport.Route, []byte) }); ok {
		retry.Requested(p.Route, data)
	}
	if p.sendDirect(packet) {
		return nil
	}
	_, err = d.publish(ctx, p, packet)
	return err
}
