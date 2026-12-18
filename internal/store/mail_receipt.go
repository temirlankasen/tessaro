package store

import (
	"context"
	"database/sql"
	"errors"

	peercrypto "github.com/temirlankasen/tessaro/internal/crypto"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

// Reserve capacity only for advancing evidence on our own submission to
// this authenticated reverse channel. Unrelated or repeated claims still pay
// the control budget. acceptPeerReceipt performs the authoritative checks.
func advancesOwnSubmission(ctx context.Context, tx *sql.Tx, grantID, body string) (bool, error) {
	r, err := protocol.DecodeReceipt([]byte(body))
	if err != nil || receiptRanks[r.Stage] < 3 {
		return false, nil
	}
	var old string
	err = tx.QueryRowContext(ctx, `SELECT o.stage FROM outbox o
 JOIN grants sent ON sent.id=o.grant_id JOIN grants incoming ON incoming.id=?
 WHERE o.id=? AND o.lane='data' AND sent.issuer=incoming.subject AND sent.subject=incoming.issuer
 AND o.channel=incoming.issuer||':'||incoming.subject`, grantID, r.MessageID).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, failure(StorageUnavailable)
	}
	return receiptRanks[old] < 9 && receiptRanks[r.Stage] > receiptRanks[old] || old == "in_doubt" && r.EvidenceKind == "native_reconciliation", nil
}

func responseKey(grantID, id string) string { return "response/" + grantID + "/" + id }

func rememberResponse(ctx context.Context, tx *sql.Tx, r InboxRequest, receipt protocol.ReceiptPayload, h protocol.RoutingHeader) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO dedup(key,message_id,digest,state,retain_until) VALUES(?,?,?,?,?)`,
		responseKey(r.GrantID, receipt.MessageID), h.MessageID, peercrypto.Digest(r.Packet), "response/"+receipt.Stage+"/"+receipt.ReasonCode, h.ExpiresAt)
	return databaseError(err)
}

// ConfirmedResponse returns a stored control packet for an exact duplicate
// even after signed progress retired it from the ordinary retry schedule.
func (s *Store) ConfirmedResponse(ctx context.Context, grantID, id string, packet []byte, now int64) ([]byte, error) {
	var key string
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT o.id,o.packet FROM dedup d JOIN outbox o ON o.id=d.message_id
 WHERE d.key=? AND d.digest=? AND o.grant_id=? AND o.lane='control'
 AND o.stage='receiver_stored' AND o.expires_at>?`, responseKey(grantID, id), peercrypto.Digest(packet), grantID, now).Scan(&key, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, failure(StorageUnavailable)
	}
	return s.unseal("outbox", key, sealed)
}
