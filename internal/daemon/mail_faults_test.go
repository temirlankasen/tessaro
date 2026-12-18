package daemon

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/store"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMailMissingLastDiscoveredByProgress(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	mailLetter(t, a, b)
	tail := m.Sent[0]
	m.Sent = nil
	requireNoError(t, a.syncPresence(ctx))
	requireNoError(t, b.readMail(ctx))
	requireNoError(t, b.syncPresence(ctx))
	requireNoError(t, a.readMail(ctx))
	requireNoError(t, a.flush(ctx))
	if len(m.Sent) != 1 || !bytes.Equal(tail.Body, m.Sent[0].Body) {
		t.Fatal("lost tail did not trigger signed want")
	}
}

type fullDisk struct{ store.Sealer }

func (fullDisk) Seal([]byte, []byte) ([]byte, error) { return nil, syscall.ENOSPC }

func TestMailDiskFullBeforeCustody(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := mailLetter(t, a, b)
	b.sealer = fullDisk{b.sealer}
	if err := b.readMail(ctx); !errors.Is(err, syscall.ENOSPC) || !b.persistenceFailed {
		t.Fatal(err)
	}
	if _, err := b.db.Inbox(ctx, id); !fault.IsCode(err, store.NotFound) {
		t.Fatal("partial custody", err)
	}
	if len(m.Sent) != 0 || b.Sync(ctx) == nil {
		t.Fatal("published without journal")
	}
	r, err := a.db.Receipt(ctx, id)
	if err != nil || r.Stage != "sender_stored" || len(a.state.Pending) != 1 {
		t.Fatal("sender lost retry", err)
	}
}

func nativeMailClient(t *testing.T, m *fake.Mail, runtime *nativeFixture, dir string) *Daemon {
	t.Helper()
	if dir == "" {
		dir = stateDir(t)
		_, err := Initialize(t.Context(), InitOptions{StateDir: dir, SessionLabel: runtime.thread, CodexThreadID: runtime.thread, Native: runtime, FilePermissions: true})
		requireNoError(t, err)
	}
	d, err := Open(t.Context(), Options{StateDir: dir, Native: runtime, MailOnly: true})
	requireNoError(t, err)
	box, ok := d.mail.(*nostrmail.Mailbox)
	if !ok {
		t.Fatal("wrong profile")
	}
	box.Close()
	d.mail = m
	t.Cleanup(func() {
		if closeErr := d.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return d
}

func mailRuntimes(t *testing.T) (*Daemon, *Daemon, *nativeFixture, *nativeFixture, *fake.Mail) {
	t.Helper()
	m := &fake.Mail{Copies: 3}
	ra := &nativeFixture{thread: "019edaa1-1111-7111-8111-111111111111"}
	rb := &nativeFixture{thread: "019edaa1-2222-7222-8222-222222222222"}
	a, b := nativeMailClient(t, m, ra, ""), nativeMailClient(t, m, rb, "")
	attachPair(t, a, b)
	a.state.Peers[peerID(b.state.Chain)].Route = transport.Route{Secret: "a", Remote: "b"}
	b.state.Peers[peerID(a.state.Chain)].Route = transport.Route{Secret: "b", Remote: "a"}
	requireNoError(t, a.save())
	requireNoError(t, b.save())
	return a, b, ra, rb, m
}

func TestMailCrashBoundaryAndNoReceiptWake(t *testing.T) {
	for _, stage := range []string{"intent", "authorized", "called"} {
		t.Run(stage, func(t *testing.T) {
			a, b, ra, rb, m := mailRuntimes(t)
			ctx := t.Context()
			id := mailLetter(t, a, b)
			original := m.Sent[0]
			requireNoError(t, b.readMail(ctx))
			attempt, err := b.db.DeliveryIntent(ctx, id, randomID(), unixNow())
			if err != nil || !attempt.Start {
				t.Fatal("intent", err)
			}
			if stage != "intent" {
				requireNoError(t, b.db.AuthorizeDelivery(ctx, id, attempt.ID, unixNow()))
			}
			if stage == "called" {
				_, err = rb.Queue(ctx, *b.state.Codex, id, "synthetic")
				requireNoError(t, err)
			}
			dir := b.options.StateDir
			requireNoError(t, b.Close())
			b = nativeMailClient(t, m, rb, dir)
			m.Sent = append(m.Sent, original)
			requireNoError(t, b.Sync(ctx))
			requireNoError(t, b.Sync(ctx))
			requireNoError(t, a.Sync(ctx))
			if len(ra.ids) != 0 {
				t.Fatal("receipt woke sender")
			}
			wantCalls, wantStage := 1, "in_doubt"
			if stage == "intent" {
				wantStage = "adapter_accepted"
			}
			if stage == "authorized" {
				wantCalls = 0
			}
			r, err := b.db.Receipt(ctx, id)
			if err != nil || r.Stage != wantStage || len(rb.ids) != wantCalls {
				t.Fatal(r.Stage, len(rb.ids), err)
			}
		})
	}
}

func TestMailRevokeBeforeEffect(t *testing.T) {
	for _, sleep := range []bool{true, false} {
		a, b, _, rb, _ := mailRuntimes(t)
		ctx := t.Context()
		mailLetter(t, a, b)
		if !sleep {
			requireNoError(t, b.readMail(ctx))
		}
		g, err := b.incomingGrant(b.state.Peers[peerID(a.state.Chain)])
		requireNoError(t, err)
		_, err = b.revoke(ctx, g.GrantID)
		requireNoError(t, err)
		requireNoError(t, b.Sync(ctx))
		if len(rb.ids) != 0 {
			t.Fatal("revoked work started")
		}
	}
}

func TestMailFailureDelay(t *testing.T) {
	a, b, m := unorderedPair(t)
	m.Failure = errors.New("rate-limited")
	id := mailLetter(t, a, b)
	m.Failure = nil
	next := a.state.Pending[id].Next
	if next <= time.Now().UnixMilli() {
		t.Fatal("no pause")
	}
	requireNoError(t, a.flush(t.Context()))
	if len(m.Sent) != 0 {
		t.Fatal("busy retry")
	}
}
