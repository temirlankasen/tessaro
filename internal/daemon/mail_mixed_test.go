package daemon

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"github.com/temirlankasen/tessaro/internal/transport/fake"
)

// Every delivery has a distinct signed sequence and ID. Each batch mixes
// reordered data, a duplicate, false OK for the last packet, a lost receipt
// and a control burst above the default grant's allowance.
func TestMailThousandMixed(t *testing.T) {
	for pair := range 10 {
		t.Run(fmt.Sprintf("pair%d", pair), func(t *testing.T) {
			parallelDaemonTest(t)
			a, b, m := unorderedPair(t)
			ids := map[string]bool{}
			for batch := range 10 {
				for range 10 {
					ids[mailLetter(t, a, b)] = true
				}
				recoverBatch(t, a, b, m)
				if n, err := b.db.ReceivedThrough(t.Context(), a.cert.Binding, b.cert.Binding); err != nil || n != uint64(10*(batch+1)) {
					t.Fatal("wrong frontier", n, err)
				}
			}
			if len(ids) != 100 || len(a.state.Pending) != 0 {
				t.Fatal("missing settlement", len(ids), len(a.state.Pending))
			}
			for id := range ids {
				r, err := a.db.Receipt(t.Context(), id)
				if err != nil || r.Stage != "receiver_stored" {
					t.Fatal("unconfirmed delivery", r.Stage, err)
				}
			}
		})
	}
}

func recoverBatch(t *testing.T, a, b *Daemon, m *fake.Mail) {
	t.Helper()
	ctx := t.Context()
	if len(m.Sent) != 10 {
		t.Fatal("unexpected sends", len(m.Sent))
	}
	tail := m.Sent[9]
	m.Sent = m.Sent[:9]
	slices.Reverse(m.Sent)
	m.Sent = append(m.Sent, m.Sent[0])
	requireNoError(t, b.readMail(ctx))
	delete(a.heartbeatSent, peerID(b.state.Chain))
	requireNoError(t, a.syncPresence(ctx))
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.syncPresence(ctx))
	requireNoError(t, a.readMail(ctx))
	requireNoError(t, a.flush(ctx))
	if len(m.Sent) != 1 || !bytes.Equal(tail.Body, m.Sent[0].Body) {
		t.Fatal("missing data recovery", len(m.Sent))
	}
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.flush(ctx))
	if len(m.Sent) != 10 {
		t.Fatal("missing control burst", len(m.Sent))
	}
	lost := m.Sent[9]
	m.Sent = m.Sent[:9]
	requireNoError(t, a.readMail(ctx))
	m.Sent = append(m.Sent, tail)
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.flush(ctx))
	if len(m.Sent) != 1 || !bytes.Equal(lost.Body, m.Sent[0].Body) {
		t.Fatal("missing receipt recovery", len(m.Sent))
	}
	requireNoError(t, a.readMail(ctx))
	requireNoError(t, a.flush(ctx))
	delete(a.heartbeatSent, peerID(b.state.Chain))
	requireNoError(t, a.syncPresence(ctx))
	requireNoError(t, b.readMail(ctx))
	if len(b.state.Pending) != 0 {
		t.Fatal("unretired controls")
	}
}
