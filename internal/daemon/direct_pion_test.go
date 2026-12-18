package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/temirlankasen/tessaro/internal/transport/direct"
)

// Real Pion ICE, DTLS and SCTP between isolated network stacks. Only the
// encrypted signaling mailbox is simulated. No external STUN or DNS.
func TestPionSignedMailboxRoundTrip(t *testing.T) {
	router, err := vnet.NewRouter(&vnet.RouterConfig{CIDR: "1.2.3.0/24", LoggerFactory: logging.NewDefaultLoggerFactory()})
	requireNoError(t, err)
	a, b, m := unorderedPair(t)
	factory := func(ip string) directFactory {
		network, netErr := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{ip}})
		requireNoError(t, netErr)
		requireNoError(t, router.AddNet(network))
		return func(offer string, wake func()) direct.Endpoint { return direct.StartOnNetwork(offer, wake, network) }
	}
	a.newDirect, b.newDirect = factory("1.2.3.4"), factory("1.2.3.5")
	requireNoError(t, router.Start())
	defer func() {
		requireNoError(t, a.Close())
		requireNoError(t, b.Close())
		requireNoError(t, router.Stop())
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	ap.LastSeenAt, bp.LastSeenAt = unixNow(), unixNow()
	advertise(t, a, b)
	advertise(t, b, a)
	wait := func() {
		select {
		case <-ctx.Done():
			t.Fatal("negotiation or delivery timeout")
		case <-a.wake:
		case <-b.wake:
		case <-time.After(10 * time.Millisecond):
		}
	}
	for ap.pair() == "" || bp.pair() == "" {
		for _, d := range []*Daemon{a, b} {
			requireNoError(t, d.syncDirect(ctx))
			requireNoError(t, d.readMail(ctx))
		}
		wait()
	}
	t.Log("selected ICE pair", ap.pair())
	if len(m.Sent) != 0 {
		t.Fatal("unexpected queued signals")
	}
	a.mail, b.mail = offlineMail{m}, offlineMail{m}
	id := mailLetter(t, a, b)
	for {
		requireNoError(t, b.syncDirect(ctx))
		requireNoError(t, b.flush(ctx))
		requireNoError(t, a.syncDirect(ctx))
		r, readErr := a.db.Receipt(ctx, id)
		requireNoError(t, readErr)
		if r.Stage == "receiver_stored" {
			break
		}
		wait()
	}
	requireNoError(t, a.flush(ctx))
	if len(m.Sent) != 0 || len(a.state.Pending) != 0 {
		t.Fatal("mailbox needed on open channel")
	}
}

func TestMailOnlyDisablesGathering(t *testing.T) {
	t.Setenv("TESSARO_MAIL_ONLY", "1")
	d := new(Daemon)
	d.enableDirect()
	if d.newDirect != nil {
		t.Fatal("mail-only started STUN")
	}
}
