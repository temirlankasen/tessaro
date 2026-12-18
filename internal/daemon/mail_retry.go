package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"time"

	"github.com/temirlankasen/tessaro/internal/codec"
	peercrypto "github.com/temirlankasen/tessaro/internal/crypto"
	"github.com/temirlankasen/tessaro/internal/identity"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
)

// progress rides the independently signed GrantUpdate path. Through retires
// only controls. Data still needs evidence for its own immutable message ID.
type progress struct {
	Sent    uint64 `json:"sent"`
	Through uint64 `json:"through"`
	Want    uint64 `json:"want,omitempty"`
	Expired uint64 `json:"expired,omitempty"`
	Until   int64  `json:"until,omitempty"`
}

func retryDelay(attempt int) time.Duration {
	ceiling := min(30*time.Second, time.Second<<min(attempt, 5))
	floor := ceiling / 2
	n, err := rand.Int(rand.Reader, big.NewInt(int64(ceiling-floor)))
	if err != nil {
		return ceiling
	}
	return floor + time.Duration(n.Int64())
}

func (d *Daemon) retryNow(id string) {
	if order, ok := d.state.Pending[id]; ok {
		order.Next = 0
		d.state.Pending[id] = order
	}
}

func (d *Daemon) publishPending(ctx context.Context, packet protocol.EncryptedPacket) error {
	id := packet.Header.MessageID
	order := d.state.Pending[id]
	if d.tryDirect(ctx, order, packet) {
		return nil
	}
	order.Direct = false
	copies, err := d.publish(ctx, d.state.Peers[order.PeerID], packet)
	if errors.Is(err, transport.ErrBusy) || copies == 0 && err == nil {
		order.Next = time.Now().Add(time.Second).UnixMilli()
		d.state.Pending[id] = order
		return nil
	}
	delay := retryDelay(order.Attempts)
	if copies > 0 {
		delay = refreshDelay(order.Attempts, copies)
	}
	order.Attempts = min(order.Attempts+1, 13)
	order.Copies = copies
	if copies > 0 {
		raw, encodeErr := codec.Canonical(packet)
		if encodeErr != nil {
			return encodeErr
		}
		order.CopyHash = peercrypto.Digest(raw)
	}
	order.Next = time.Now().Add(delay).UnixMilli()
	d.state.Pending[id] = order
	if saveErr := d.save(); saveErr != nil {
		return saveErr
	}
	return err
}

func refreshDelay(attempts, copies int) time.Duration {
	base := 30 * time.Second
	if copies >= 2 {
		base = 10 * time.Minute
	}
	return min(6*time.Hour, base<<min(attempts, 12))
}

func nextBootstrap(attempts *int) int64 {
	wait := min(3*time.Hour, 30*time.Second<<min(*attempts, 9))
	*attempts = min(10, *attempts+1)
	return unixNow() + int64(wait/time.Second)
}

func (d *Daemon) mailProgress(ctx context.Context, id string, p *peerState) (*progress, error) {
	cert, err := identity.VerifyChain(p.Chain, identity.RootFingerprint(p.Chain.RootPublicKey), unixNow())
	if err != nil {
		return nil, err
	}
	through, err := d.db.ReceivedThrough(ctx, cert.Binding, d.cert.Binding)
	if err != nil {
		return nil, err
	}
	u := &progress{Sent: d.state.Sequences[id], Through: through}
	if p.RemoteSent > through {
		u.Want = through + 1
	}
	for _, o := range d.state.Pending {
		if o.PeerID == id && o.SenderSeq == p.RemoteThrough+1 && o.Expires > 0 && o.Expires <= unixNow()-floorGrace {
			u.Expired, u.Until = o.SenderSeq, o.Expires
			break
		}
	}
	return u, nil
}

func (d *Daemon) acceptProgress(ctx context.Context, p *peerState, cert identity.SessionCertificate, u progress) error {
	id := peerID(p.Chain)
	if u.Sent > protocol.MaxSafeInteger || u.Through > d.state.Sequences[id] || u.Want != 0 && u.Want != u.Through+1 || u.Expired > u.Sent || u.Expired == 0 && u.Until != 0 {
		return invalidHandshake()
	}
	through, err := d.db.ReceivedThrough(ctx, cert.Binding, d.cert.Binding)
	if err != nil {
		return err
	}
	if u.Expired > 0 {
		if u.Until <= 0 || u.Until > unixNow()-floorGrace || u.Expired > through+1 {
			return invalidHandshake()
		}
		if u.Expired == through+1 {
			if err = d.skipLost(ctx, p, cert, u.Expired); err != nil {
				return err
			}
			delete(d.heartbeatSent, id)
		}
	}
	if u.Sent > p.RemoteSent && u.Sent > through {
		delete(d.heartbeatSent, id)
	}
	p.RemoteSent = max(p.RemoteSent, u.Sent)
	p.RemoteThrough = max(p.RemoteThrough, u.Through)
	for key, o := range d.state.Pending {
		if o.PeerID != id {
			continue
		}
		if o.SenderSeq == u.Want && u.Want > p.RemoteThrough {
			d.retryNow(key)
		}
		if o.SenderSeq > p.RemoteThrough {
			continue
		}
		if o.Control {
			if err = d.db.ConfirmControl(ctx, key); err != nil {
				return err
			}
			delete(d.state.Pending, key)
		} else if o.Expires > 0 && o.Expires <= unixNow() {
			delete(d.state.Pending, key)
		}
	}
	return d.save()
}

func (d *Daemon) noteMail(id string, m protocol.MessagePayload, duplicate bool) {
	if d.mail == nil {
		return
	}
	p := d.state.Peers[id]
	p.RemoteSent = max(p.RemoteSent, m.SenderSeq)
	if duplicate {
		for k, o := range d.state.Pending {
			if o.PeerID == id && o.ReceiptFor == m.MessageID {
				d.retryNow(k)
			}
		}
	}
}
