package daemon

import (
	"testing"
	"time"
)

func TestSignedSignalLifetimeBoundary(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, _, x, _ := directPeers(t)
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	signal := directSignal{Generation: 1, Attempt: randomID(), SDP: x.Local()}
	for _, ttl := range []int64{121, 120} {
		offer, err := a.handshakePacketTTL(ap, handshake{Signal: &signal}, ttl)
		requireNoError(t, err)
		requireNoError(t, b.receive(t.Context(), offer, 0))
		if (bp.path != nil) != (ttl == 120) {
			t.Fatalf("wrong admission for %ds", ttl)
		}
	}
}
func TestSignedAnswerRequiresExactGeneration(t *testing.T) {
	a, b, _, x, y := directPeers(t)
	ctx := t.Context()
	requireNoError(t, a.syncDirect(ctx))
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	for _, generation := range []uint64{ap.ICEGeneration + 1, ap.ICEGeneration} {
		signal := directSignal{Generation: generation, Attempt: ap.path.attempt, Answer: true, SDP: y.Local()}
		answer, err := b.handshakePacketTTL(bp, handshake{Signal: &signal}, signalTTL)
		requireNoError(t, err)
		requireNoError(t, a.receive(ctx, answer, 0))
		if x.answered != (generation == ap.ICEGeneration) {
			t.Fatal("answer generation was not enforced")
		}
	}
}
