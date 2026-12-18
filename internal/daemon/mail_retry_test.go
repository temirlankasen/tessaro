package daemon

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

func TestMailLostTailAndReceipt(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	send := func() string {
		result, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: id, Body: "payload"})
		if err != nil {
			t.Fatal(err)
		}
		r, ok := result.(protocol.ReceiptPayload)
		if !ok || r.Stage != "sender_stored" {
			t.Fatal(result)
		}
		return r.MessageID
	}
	first := send()
	last := send()
	if len(m.Sent) != 2 {
		t.Fatal("unpaced retries", len(m.Sent))
	}
	tail := m.Sent[1]
	m.Sent = m.Sent[:1]
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.Sent) != 1 {
		t.Fatal(len(m.Sent))
	}
	receipt := m.Sent[0]
	m.Sent = nil
	for _, k := range []string{first, last} {
		a.retryNow(k)
	}
	m.Failure = errors.New("rate limit")
	if a.flush(ctx) == nil || len(a.state.Pending) != 2 {
		t.Fatal("rate limit spent pending")
	}
	m.Failure = nil
	for _, k := range []string{first, last} {
		a.retryNow(k)
	}
	if err := a.flush(ctx); err != nil || len(m.Sent) != 2 || !bytes.Equal(tail.Body, m.Sent[1].Body) {
		t.Fatal("changed retry", err)
	}
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(ctx); err != nil || len(m.Sent) != 2 || !bytes.Equal(receipt.Body, m.Sent[0].Body) {
		t.Fatal("lost receipt", len(m.Sent), err)
	}
	m.Sent[0], m.Sent[1] = m.Sent[1], m.Sent[0]
	if err := a.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.flush(ctx); err != nil || len(a.state.Pending) != 0 {
		t.Fatal("receipts did not settle", err, len(a.state.Pending))
	}
	for _, k := range []string{first, last} {
		r, err := a.db.Receipt(ctx, k)
		if err != nil || r.Stage != "receiver_stored" {
			t.Fatal(r, err)
		}
	}
	if n, err := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestMailGapAndExpiry(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	for range 2 {
		if _, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: id, Body: "future"}); err != nil {
			t.Fatal(err)
		}
	}
	first := m.Sent[0]
	m.Sent = m.Sent[1:]
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	p := b.state.Peers[peerID(a.state.Chain)]
	if err := b.acceptProgress(ctx, p, a.cert, progress{Sent: 2, Expired: 1, Until: unixNow() + 1}); err == nil {
		t.Fatal("premature expiry")
	}
	if err := b.acceptProgress(ctx, p, a.cert, progress{Sent: 2, Expired: 2, Until: unixNow() - floorGrace - 1}); err == nil {
		t.Fatal("skipped unknown sequence")
	}
	m.Sent = append(m.Sent, first)
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for i := range 1000 {
		if delay := retryDelay(i); delay < 500*time.Millisecond || delay > 30*time.Second {
			t.Fatal(delay)
		}
	}
}

func TestMailSignedGapRequest(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	for range 2 {
		if _, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: id, Body: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	first := m.Sent[0]
	m.Sent = m.Sent[1:]
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	peers, err := b.peerList(ctx)
	if err != nil || len(peers) != 1 || peers[0].MissingSequence != 1 {
		t.Fatal(peers, err)
	}
	if err = b.syncPresence(ctx); err != nil {
		t.Fatal(err)
	}
	if err = a.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if err = a.flush(ctx); err != nil || len(m.Sent) != 1 || !bytes.Equal(m.Sent[0].Body, first.Body) {
		t.Fatal(err, len(m.Sent))
	}
}

func TestMailThousandDeliveries(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	for range 5 {
		if _, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: peerID(b.state.Chain), Body: "replay"}); err != nil {
			t.Fatal(err)
		}
	}
	original := m.Sent
	m.Sent = nil
	for i := range 1000 {
		m.Sent = append(m.Sent, original[4-i%5])
	}
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); err != nil || n != 5 || len(b.state.Pending) != 5 {
		t.Fatal(n, err, len(b.state.Pending))
	}
}

func TestMailExpiryGuard(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	mailLetter(t, a, b)
	id := mailLetter(t, a, b)
	m.Sent = m.Sent[1:]
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	p := b.state.Peers[peerID(a.state.Chain)]
	for _, u := range []progress{
		{Sent: 2, Expired: 1, Until: 0},
		{Sent: 2, Expired: 1, Until: unixNow() - floorGrace + 1},
		{Sent: 2, Expired: 2, Until: unixNow() - floorGrace},
	} {
		if err := b.acceptProgress(ctx, p, a.cert, u); err == nil {
			t.Errorf("invalid expiry accepted: %+v", u)
		}
		if n, err := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); err != nil || n != 0 {
			t.Fatalf("invalid expiry advanced frontier to %d", n)
		}
	}
	valid := progress{Sent: 2, Expired: 1, Until: unixNow() - floorGrace}
	packet, err := a.handshakePacket(a.state.Peers[peerID(b.state.Chain)], handshake{Heartbeat: true, Progress: &valid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.publish(ctx, a.state.Peers[peerID(b.state.Chain)], packet); err != nil {
		t.Fatal(err)
	}
	if err = b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	if n, readErr := b.db.ReceivedThrough(ctx, a.cert.Binding, b.cert.Binding); readErr != nil || n != 2 {
		t.Fatal(n, readErr)
	}
	if item, readErr := b.db.Inbox(ctx, id); readErr != nil || item.State != "pending" {
		t.Fatal(item.State, readErr)
	}
}
