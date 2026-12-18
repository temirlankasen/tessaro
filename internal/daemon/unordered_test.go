package daemon

import (
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"testing"
)

func unorderedPair(t *testing.T) (*Daemon, *Daemon, *fake.Mail) {
	t.Helper()
	a, b := pairedStores(t)
	m := &fake.Mail{Copies: 3}
	a.mail, b.mail = m, m
	a.state.Peers[peerID(b.state.Chain)].Route = transport.Route{Secret: "a", Remote: "b"}
	b.state.Peers[peerID(a.state.Chain)].Route = transport.Route{Secret: "b", Remote: "a"}
	return a, b, m
}

func TestUnorderedCustody(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	if _, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: id, Body: "example"}); err != nil {
		t.Fatal(err)
	}
	if len(m.Sent) != 1 || len(a.state.Pending) != 1 {
		t.Fatal("copy acceptance spent custody")
	}
	if floor, err := a.unrelayedFloor(ctx, id, unixNow()); err != nil || floor != 0 {
		t.Fatal(floor, err)
	}
	m.Sent = append(m.Sent, m.Sent[0])
	if err := b.readMail(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := b.db.ListInbox(ctx, 10)
	if err != nil || len(items) != 1 || len(b.state.Pending) != 1 {
		t.Fatal(items, err)
	}
	if n, err := b.db.AckFrontier(ctx, b.mailbox()); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
