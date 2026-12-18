package daemon

import (
	"bytes"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

func mailLetter(t *testing.T, a, b *Daemon) string {
	t.Helper()
	v, err := a.send(t.Context(), localipc.Request{Kind: "coauthor", Peer: peerID(b.state.Chain), Body: "synthetic"})
	r, ok := v.(protocol.ReceiptPayload)
	if err != nil || !ok || r.Stage != "sender_stored" {
		t.Fatal("send", err)
	}
	return r.MessageID
}

func TestMailReceiptBurstAndConfirmedReplay(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	var ids []string
	for range 8 {
		ids = append(ids, mailLetter(t, a, b))
	}
	first := m.Sent[0]
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(ctx); err != nil || len(m.Sent) != 8 {
		t.Fatal("receipt count", len(m.Sent), err)
	}
	saved := m.Sent[0]
	if err := a.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		r, err := a.db.Receipt(ctx, id)
		if err != nil || r.Stage != "receiver_stored" {
			t.Errorf("receipt %d: %s %v", i+1, r.Stage, err)
		}
	}
	if err := a.syncPresence(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.readMail(ctx); err != nil || len(b.state.Pending) != 0 {
		t.Fatal("through", err)
	}
	m.Sent = append(m.Sent, first)
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(ctx); err != nil || len(m.Sent) != 1 || !bytes.Equal(saved.Body, m.Sent[0].Body) {
		t.Fatal("missing exact confirmed receipt", len(m.Sent), err)
	}
}

func TestMailBadPeerIsIsolated(t *testing.T) {
	a, b, _ := unorderedPair(t)
	_, other := pairedStores(t)
	attachPair(t, b, other)
	b.state.Peers[peerID(other.state.Chain)].Chain.Device += "broken"
	id := mailLetter(t, a, b)
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.Inbox(t.Context(), id); err != nil {
		t.Fatal("healthy pair stalled", err)
	}
}

func TestMailBackoffAndSleepingInvite(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m := unorderedPair(t)
	id := mailLetter(t, a, b)
	o := a.state.Pending[id]
	o.Attempts = 12
	o.Next = 0
	a.state.Pending[id] = o
	m.Copies = 1
	if err := a.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if time.Until(time.UnixMilli(a.state.Pending[id].Next)) < time.Hour {
		t.Fatal("immediate full retransmission")
	}
	raw := mintMail(t, a)
	if _, err := b.join(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
	start := unixNow()
	for _, j := range b.state.Joining {
		for range 12 {
			if err := b.syncMailJoin(t.Context(), j); err != nil {
				t.Fatal(err)
			}
			clockFrozen.Store(j.nextSend)
		}
		if j.nextSend-start < 3600 {
			t.Fatal("request repeated every 30 seconds")
		}
	}
}

func TestMailSignedRejection(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	result, err := a.send(ctx, localipc.Request{Kind: "inform", Peer: peerID(b.state.Chain), Body: "not enabled"})
	if err != nil {
		t.Fatal(err)
	}
	submitted, ok := result.(protocol.ReceiptPayload)
	if !ok {
		t.Fatal("submission")
	}
	letter := m.Sent[0]
	for i := range 2 {
		if i != 0 {
			m.Sent = append(m.Sent, letter)
		}
		if err = b.readMail(ctx); err != nil {
			t.Fatal(err)
		}
		if err = b.flush(ctx); err != nil || len(m.Sent) != 1 {
			t.Fatal("unsigned or missing rejection", err, len(m.Sent))
		}
		if i == 0 {
			m.Sent = nil
		}
	}
	if err = a.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err = a.flush(ctx); err != nil || len(m.Sent) != 0 {
		t.Fatal("retry or receipt loop", err)
	}
	r, err := a.db.Receipt(ctx, submitted.MessageID)
	if err != nil || r.Stage != "rejected" || r.ReasonCode != "scope_denied" {
		t.Fatal(r, err)
	}
}

func TestMailExpiredUnconfirmed(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := mailLetter(t, a, b)
	m.Sent = nil
	clockFrozen.Store(a.state.Pending[id].Expires + floorGrace)
	if err := a.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := a.db.Receipt(ctx, id)
	if err != nil || r.Stage != "expired_unconfirmed" {
		t.Fatal(r, err)
	}
	if err = a.flush(ctx); err != nil || len(m.Sent) != 0 {
		t.Fatal("expired data retried", err)
	}
	p, err := a.mailProgress(ctx, peerID(b.state.Chain), a.state.Peers[peerID(b.state.Chain)])
	if err != nil || p.Expired != 1 {
		t.Fatal("lost signed expiry evidence", err)
	}
}
