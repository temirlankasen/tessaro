package daemon

import (
	"context"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/store"
	"sort"
	"time"
)

func (d *Daemon) flush(ctx context.Context) error {
	ids := make([]string, 0, len(d.state.Pending))
	for id := range d.state.Pending {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := d.state.Pending[ids[i]], d.state.Pending[ids[j]]
		if a.PeerID != b.PeerID {
			return a.PeerID < b.PeerID
		}
		return a.SenderSeq < b.SenderSeq
	})
	sent := 0
	var result error
	blocked := map[string]bool{}
	for _, id := range ids {
		peerID := d.state.Pending[id].PeerID
		if blocked[peerID] {
			continue
		}
		peer := d.state.Peers[peerID]
		if peer == nil {
			continue
		}
		order := d.state.Pending[id]
		if d.mail != nil && order.Expires != 0 && order.Expires <= unixNow() && order.SenderSeq > peer.RemoteThrough {
			continue
		}
		raw, err := d.db.OutboxPacket(ctx, id)
		if fault.IsCode(err, store.NotFound) {
			delete(d.state.Pending, id)
			if err = d.save(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if peer.IncomingRevoked {
			control, laneErr := d.db.OutboxIsControl(ctx, id)
			if laneErr != nil {
				return laneErr
			}
			// The independent outgoing grant can retain old data custody after
			// local revoke. Do not submit it or treat it as a failed receipt.
			if !control {
				continue
			}
			if peer.Revoked || peer.NotificationsUnavailable {
				if err = d.stopRevokedReceipt(ctx, id, peer); err != nil {
					return err
				}
				continue
			}
		}
		if peer.SequenceBlocked && !peer.IncomingRevoked || peer.Revoked {
			continue
		}
		p, decodeErr := protocol.DecodePacket(raw)
		if decodeErr != nil {
			return decodeErr
		}
		if d.mail != nil && order.Next > time.Now().UnixMilli() && (!order.Direct || peer.pair() != "") {
			continue
		}
		if err = d.sendPacket(ctx, p); err != nil {
			if retryCustody(err) {
				return err
			}
			if peer.IncomingRevoked && revokedRouteDenial(err) {
				if err = d.stopRevokedReceipt(ctx, id, peer); err != nil {
					return err
				}
				continue
			}
			blocked[peerID] = d.mail == nil
			if result == nil {
				result = err
			}
		}
		sent++
		if sent >= 100 {
			d.signal()
			break
		}
	}
	return result
}
