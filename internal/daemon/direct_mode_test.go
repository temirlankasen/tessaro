package daemon

import (
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestDirectDefaultAndPerPairSwitch(t *testing.T) {
	t.Setenv("TESSARO_MAIL_ONLY", "")
	d := new(Daemon)
	d.enableDirect()
	if d.newDirect == nil {
		t.Fatal("WebRTC not enabled by default")
	}
	a, b, m, x, _ := directPeers(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	p := a.state.Peers[id]
	connectDirect(t, a, b, m)
	_, third := pairedStores(t)
	attachPair(t, a, third)
	req := localipc.Request{Session: a.state.Label, Method: "direct.off", Peer: id}
	if _, err := a.dispatchTest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if !x.closed || a.directEligible(ctx, p) || p.pair() != "" || !p.MailOnly || a.state.Peers[peerID(third.state.Chain)].MailOnly {
		t.Fatal("pair switch leaked or failed to stop live path")
	}
	saved, err := loadState(a.options.StateDir, a.sealer)
	if err != nil || !saved.Peers[id].MailOnly {
		t.Fatal("preference lost on restart", err)
	}
	mailLetter(t, a, b)
	if len(m.Sent) == 0 || len(x.other.frames) != 0 {
		t.Fatal("mail fallback missing")
	}
	req.Method = "direct.on"
	if _, err = a.dispatchTest(ctx, req); err != nil || !a.directEligible(ctx, p) {
		t.Fatal("re-enable failed", err)
	}
}

func TestDirectOffBlocksOfferAndAdvertisement(t *testing.T) {
	atClock(t, time.Now().Unix())
	a, b, _, _, _ := directPeers(t)
	ctx := t.Context()
	ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
	requireNoError(t, a.syncDirect(ctx))
	if ap.path == nil {
		t.Fatal("fixture")
	}
	_, err := b.dispatchTest(ctx, localipc.Request{Method: "direct.off", Peer: peerID(a.state.Chain), Session: b.state.Label})
	requireNoError(t, err)
	requireNoError(t, b.readMail(ctx))
	if bp.path != nil || bp.ICEGeneration != 0 {
		t.Fatal("disabled responder gathered ICE")
	}
	advertise(t, b, a)
	if ap.directUntil != 0 || ap.path != nil {
		t.Fatal("disabled peer still advertised ready")
	}
}

func TestDirectPreferenceCrossesPendingInviteAndJoin(t *testing.T) {
	for _, creatorOff := range []bool{false, true} {
		ctx := t.Context()
		m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
		a, b := mailClient(t, m), mailClient(t, m)
		v, err := a.createInvite(ctx, localipc.Request{MailOnly: creatorOff})
		requireNoError(t, err)
		var entry struct {
			URL    string
			Direct string
		}
		decodeResult(t, v, &entry)
		if entry.URL == "" || entry.Direct == "" {
			t.Fatal("missing pairing choice")
		}
		_, err = b.dispatchTest(ctx, localipc.Request{Method: "join.text", Scope: "coauthor", Session: b.state.Label, InvitationText: entry.URL, MailOnly: !creatorOff})
		requireNoError(t, err)
		for _, side := range []*Daemon{b, a, b, a, b, b, a} {
			requireNoError(t, side.Sync(ctx))
		}
		ap, bp := a.state.Peers[peerID(b.state.Chain)], b.state.Peers[peerID(a.state.Chain)]
		if !ap.connected() || !bp.connected() || ap.MailOnly != creatorOff || bp.MailOnly == creatorOff {
			t.Fatal("pairing preference crossed directions")
		}
	}
}

func TestDirectPreferenceCannotChangeDuringReuse(t *testing.T) {
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b := mailClient(t, m), mailClient(t, m)
	ctx := t.Context()
	raw := mintMail(t, a)
	if _, err := a.createInvite(ctx, localipc.Request{Reuse: true, MailOnly: true}); err == nil {
		t.Fatal("reused an invitation that could gather ICE")
	}
	r := localipc.Request{Session: b.state.Label, Method: "join.text", InvitationText: raw, Scope: "coauthor", MailOnly: true}
	if _, err := b.dispatchTest(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.MailOnly = false
	if _, err := b.dispatchTest(ctx, r); err == nil {
		t.Fatal("repeated paste changed opt-out")
	}
}

func TestDirectSwitchOwnerOnlyAndGlobalOverride(t *testing.T) {
	a, b, _, _, _ := directPeers(t)
	id := peerID(b.state.Chain)
	r := localipc.Request{Method: "direct.off", Peer: id, Session: a.state.Label}
	v, err := a.dispatchTest(t.Context(), localipc.Request{Session: a.state.Label, Method: "hello"})
	requireNoError(t, err)
	var hello struct{ Capability string }
	decodeResult(t, v, &hello)
	r.Capability = hello.Capability
	if _, err = a.dispatchTest(t.Context(), r); err == nil || a.state.Peers[id].MailOnly {
		t.Fatal("MCP changed privacy setting")
	}
	r.Capability = ""
	if _, err = a.dispatchTest(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	a.newDirect = nil
	r.Method = "direct.on"
	if _, err = a.dispatchTest(t.Context(), r); err == nil || !a.state.Peers[id].MailOnly {
		t.Fatal("global override bypassed")
	}
}
