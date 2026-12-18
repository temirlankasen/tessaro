package daemon

import (
	"context"
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/adapters/orca"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
)

func anotherBotPeer(t *testing.T, b *Daemon) *Daemon {
	t.Helper()
	m, ok := b.mail.(*fake.Mail)
	if !ok {
		t.Fatal("mail fixture")
	}
	c := mailClient(t, m)
	_, err := c.join(t.Context(), mintMail(t, b))
	requireNoError(t, err)
	for _, side := range []*Daemon{c, b, c, b, c, c, b} {
		requireNoError(t, side.Sync(t.Context()))
	}
	return c
}

func botLetter(t *testing.T, a, b *Daemon, kind, body string) string {
	t.Helper()
	v, err := a.send(t.Context(), localipc.Request{Peer: peerID(b.state.Chain), Kind: kind, Body: body})
	requireNoError(t, err)
	r, ok := v.(protocol.ReceiptPayload)
	if !ok {
		t.Fatal("no receipt")
	}
	return r.MessageID
}

func TestPassiveRevokedReturnDoesNotStarve(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		t.Run(map[bool]string{true: "desktop", false: "orca"}[desktop], func(t *testing.T) {
			a, b, f := botPair(t, !desktop)
			ctx := t.Context()
			c := anotherBotPeer(t, b)
			notices := 0
			if desktop {
				b.state.Orca, b.state.Desktop = nil, true
				b.desktopNotice = func(context.Context) error { notices++; return nil }
			}
			bad := botLetter(t, a, b, "inform", "old")
			good := botLetter(t, c, b, "inform", "new")
			if !desktop {
				mailLetter(t, c, b)
			}
			requireNoError(t, b.readMail(ctx))
			b.state.Peers[peerID(a.state.Chain)].Revoked = true
			for range 2 {
				requireNoError(t, b.deliverNative(ctx))
			}
			for id, stage := range map[string]string{bad: "rejected", good: "offered"} {
				r, err := b.db.Receipt(ctx, id)
				if err != nil || r.Stage != stage {
					t.Fatal(stage, r.Stage, err)
				}
			}
			if desktop && notices != 1 || !desktop && (len(f.sent) != 2 || f.sent[0].Wake || !f.sent[1].Wake) {
				t.Fatal("healthy peer starved")
			}
		})
	}
}

func TestBotPoisonedHeadDoesNotBlockAnotherPeer(t *testing.T) {
	a, b, f := botPair(t, true)
	c := anotherBotPeer(t, b)
	bad := mailLetter(t, a, b)
	requireNoError(t, b.readMail(t.Context()))
	delete(b.state.Peers, peerID(a.state.Chain))
	requireNoError(t, b.deliverBot(t.Context()))
	good := mailLetter(t, c, b)
	requireNoError(t, b.readMail(t.Context()))
	requireNoError(t, b.deliverBot(t.Context()))
	rejected, err := b.db.Receipt(t.Context(), bad)
	if err != nil || rejected.Stage != "rejected" || len(f.sent) != 1 || !strings.Contains(f.sent[0].Text, good) {
		t.Fatal("bad head stalled queue", err)
	}
}

func TestBotOversizeRejectedBeforeSubmit(t *testing.T) {
	a, b, f := botPair(t, true)
	id := botLetter(t, a, b, "coauthor", strings.Repeat("\U000F0000", 11000))
	requireNoError(t, b.Sync(t.Context()))
	r, err := b.db.Receipt(t.Context(), id)
	if err != nil || r.Stage != "rejected" || r.ReasonCode != "too_large" || len(f.sent) != 0 {
		t.Fatal("oversized frame reached runtime", r.Stage, err)
	}
	mailLetter(t, a, b)
	requireNoError(t, b.Sync(t.Context()))
	if len(f.sent) != 1 {
		t.Fatal("later delivery stalled")
	}
}

type refusingBot struct{ botProbe }

func (*refusingBot) Send(context.Context, orca.Binding, orca.Message) (orca.Acceptance, error) {
	return orca.Acceptance{}, orca.ErrRejected
}
func TestBotKnownRefusalIsFinal(t *testing.T) {
	a, b, f := botPair(t, true)
	b.bot = &refusingBot{}
	id := mailLetter(t, a, b)
	requireNoError(t, b.Sync(t.Context()))
	r, err := b.db.Receipt(t.Context(), id)
	if err != nil || r.Stage != "rejected" {
		t.Fatal("known refusal misreported", r.Stage, err)
	}
	b.bot = f
	mailLetter(t, a, b)
	requireNoError(t, b.Sync(t.Context()))
	if len(f.sent) != 1 {
		t.Fatal("refusal stopped other submissions")
	}
}
