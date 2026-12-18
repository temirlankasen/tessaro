package daemon

import (
	"context"

	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/localipc"
)

// Keep the owner's preference separate from the negotiated path. Neither
// a signed peer heartbeat nor a reconnect grants permission to gather ICE.
func (d *Daemon) directMode(mailOnly bool) string {
	if mailOnly {
		return "off"
	}
	if d.newDirect == nil {
		return "disabled_globally"
	}
	return "on"
}

func (d *Daemon) setDirect(r localipc.Request) (any, error) {
	p := d.state.Peers[r.Peer]
	if d.mail == nil || p == nil || r.Capability != "" {
		return nil, fault.New(fault.ScopeDenied)
	}
	off := r.Method == "direct.off"
	if !off && d.newDirect == nil {
		return nil, localipc.NewError("unsupported", "disabled_globally")
	}
	if off != p.MailOnly {
		p.MailOnly = off
		if off {
			p.stopDirect()
			p.directUntil = 0
			for key, order := range d.state.Pending {
				if order.PeerID == r.Peer && order.Direct {
					order.Next = 0
					d.state.Pending[key] = order
				}
			}
		}
		delete(d.heartbeatSent, r.Peer)
		if err := d.save(); err != nil {
			return nil, err
		}
		d.signal()
	}
	return map[string]string{"direct": d.directMode(p.MailOnly)}, nil
}

func (d *Daemon) joinSelected(ctx context.Context, raw string, r localipc.Request) (any, error) {
	return d.joinWithCapability(ctx, raw, r.Capability, r.MailOnly)
}
