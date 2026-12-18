package daemon

import (
	"github.com/temirlankasen/tessaro/internal/transport"
	"testing"
)

func TestMailBusyDoesNotSpendProgressOrInvitation(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := mailLetter(t, a, b)
	old := a.state.Pending[id]
	a.retryNow(id)
	m.Failure = transport.ErrBusy
	requireNoError(t, a.flush(ctx))
	if got := a.state.Pending[id]; got.Copies != old.Copies || got.Attempts != old.Attempts {
		t.Fatal("busy erased accepted copies")
	}
	requireNoError(t, a.syncPresence(ctx))
	if len(a.heartbeatSent) != 0 {
		t.Fatal("unscheduled progress counted")
	}
	raw := mintMail(t, a)
	if _, err := b.join(ctx, raw); err != nil {
		t.Fatal(err)
	}
	for _, j := range b.state.Joining {
		if b.syncMailJoin(ctx, j) == nil || j.Attempts != 0 || j.nextSend != 0 {
			t.Fatal("unscheduled request counted")
		}
	}
	m.Failure = nil
	requireNoError(t, a.syncPresence(ctx))
	if len(a.heartbeatSent) != 1 {
		t.Fatal("lost retry")
	}
}

type deniedOperator struct{ transport.Mail }

func (deniedOperator) ConfirmedCopies(transport.Route, string) int { return 1 }

func TestMailDoesNotReportRejectedCopy(t *testing.T) {
	a, b, m := unorderedPair(t)
	id := mailLetter(t, a, b)
	if a.state.Pending[id].Copies != 3 {
		t.Fatal("fixture")
	}
	a.mail = deniedOperator{m}
	peers, err := a.peerList(t.Context())
	if err != nil || peers[0].OperatorCopies[id] != 1 {
		t.Fatal("stale operator count", err)
	}
}
