package daemon

import (
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestSignedRouteHandover(t *testing.T) {
	a, b, m := unorderedPair(t)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	ap, bp := a.state.Peers[id], b.state.Peers[peerID(a.state.Chain)]
	aKey, aAddr := nostrmail.Generate()
	bKey, bAddr := nostrmail.Generate()
	ap.Route.Secret, ap.Route.Remote = aKey, bAddr
	bp.Route.Secret, bp.Route.Remote = bKey, aAddr
	m.Public = nostrmail.Public
	oldGrant := bp.Outgoing
	request := localipc.Request{Method: "routes.set", Session: a.state.Label, Peer: id, Body: "134"}
	if _, err := a.dispatchTest(ctx, request); err != nil {
		t.Fatal(err)
	}
	if ap.readRoute().Operators != "1234" {
		t.Fatal("old inbox lost before ack")
	}
	requireNoError(t, a.syncRoutes(ctx))
	if len(m.Sent) != 1 {
		t.Fatal("missing signed change")
	}
	saved := m.Sent[0]
	requireNoError(t, b.readMail(ctx))
	if bp.Route.Operators != "134" || bp.Outgoing != oldGrant || bp.Route.Remote != aAddr {
		t.Fatal("route or authority changed incorrectly")
	}
	requireNoError(t, b.syncRoutes(ctx))
	requireNoError(t, a.readMail(ctx))
	if ap.readRoute().Operators != "134" {
		t.Fatal("old inbox not retired")
	}
	request.Body = "124"
	if _, err := a.dispatchTest(ctx, request); err != nil {
		t.Fatal(err)
	}
	exported, err := a.routeExport(ap)
	requireNoError(t, err)
	if err = b.routeImport(ctx, bp, exported+"x"); err == nil {
		t.Fatal("tamper accepted")
	}
	requireNoError(t, b.routeImport(ctx, bp, exported))
	m.Sent = append(m.Sent, saved)
	requireNoError(t, b.readMail(ctx))
	if bp.Route.Operators != "124" {
		t.Fatal("rollback")
	}
	bp.IncomingRevoked = true
	if err = b.routeImport(ctx, bp, exported); err == nil {
		t.Fatal("revoked import")
	}
	for _, codes := range []string{"", "1", "14x", "41", "114", "12345", "https://evil.invalid", strings.Repeat("4", 4096)} {
		if nostrmail.ValidOperators(codes) {
			t.Fatal("unsafe codes")
		}
	}
}
