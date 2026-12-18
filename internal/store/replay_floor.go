package store

import (
	"context"
	"database/sql"

	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/identity"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

// RaiseReplayFloor skips sender sequences consumed under a superseded grant.
// A relinked peer keeps its channel and counter, so packets lost with the old
// link would otherwise park every later message. The floor never moves down.
func (s *Store) RaiseReplayFloor(ctx context.Context, sender, recipient identity.Binding, floor uint64) error {
	if floor == 0 {
		return nil
	}
	if floor > protocol.MaxSafeInteger {
		return failure(fault.InvalidEncoding)
	}
	channel := channelKey(sender, recipient)
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO dedup(key,message_id,digest,sender_seq,state,retain_until) VALUES(?,'','',?,'replay_floor',0) ON CONFLICT(key) DO UPDATE SET sender_seq=max(sender_seq,excluded.sender_seq)`, "replay_floor/"+channel, floor)
		return databaseError(err)
	})
}

// ReceivedThrough reads the contiguous sender frontier after folding committed
// decisions. Parked ciphertext and transport acknowledgments cannot advance it.
func (s *Store) ReceivedThrough(ctx context.Context, sender, recipient identity.Binding) (uint64, error) {
	channel := channelKey(sender, recipient)
	var through uint64
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := compactChannel(ctx, tx, channel, 0); err != nil {
			return err
		}
		var err error
		through, err = replayFloor(ctx, tx, channel)
		return err
	})
	return through, err
}

// ConfirmControl closes a receipt only after verified reverse-channel progress.
func (s *Store) ConfirmControl(ctx context.Context, id string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE outbox SET stage='receiver_stored' WHERE id=? AND lane='control' AND stage='sender_stored'", id)
		return databaseError(err)
	})
}
