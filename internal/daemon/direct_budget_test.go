package daemon

import (
	"testing"
	"time"
)

func TestDirectResponderBudgetAndReset(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, m, x, y := directPeers(t)
	ctx := t.Context()
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	requireNoError(t, a.syncDirect(ctx))
	requireNoError(t, b.readMail(ctx))
	if bp.ICEAfter <= unixNow() || bp.ICEFailures != 1 {
		t.Fatal("responder did not reserve budget")
	}
	saved, err := loadState(b.options.StateDir, b.sealer)
	requireNoError(t, err)
	if saved.Peers[peerID(a.state.Chain)].ICEAfter != bp.ICEAfter {
		t.Fatal("lost persisted pause")
	}
	requireNoError(t, b.syncDirect(ctx))
	requireNoError(t, a.readMail(ctx))
	if !x.ready || !y.ready || len(m.Sent) != 0 {
		t.Fatal("fixture")
	}
	for _, d := range []*Daemon{a, b} {
		requireNoError(t, d.syncDirect(ctx))
	}
	for _, p := range []*peerState{ap, bp} {
		if p.ICEAfter != 0 || p.ICEFailures != 0 {
			t.Fatal("budget did not reset on open")
		}
	}
}

func TestDirectResponderCannotBeRushed(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, _, x, y := directPeers(t)
	ctx := t.Context()
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	requireNoError(t, a.syncDirect(ctx))
	requireNoError(t, b.readMail(ctx))
	y.Close()
	requireNoError(t, b.syncDirect(ctx))
	clockFrozen.Store(unixNow() + 20)
	offer, err := a.handshakePacketTTL(ap, handshake{Signal: &directSignal{Generation: 2, Attempt: randomID(), SDP: x.Local()}}, signalTTL)
	requireNoError(t, err)
	requireNoError(t, b.receive(ctx, offer, 0))
	if bp.path != nil || bp.ICEGeneration != 1 {
		t.Fatal("premature second offer")
	}
}
