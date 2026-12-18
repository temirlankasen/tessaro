package daemon

import (
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestClaudeMailboxOwnerPasteToLiveFrame(t *testing.T) {
	ctx := t.Context()
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b := mailClient(t, m), mailClient(t, m)
	capability := provenJoinCapability(t, b)
	ownerPastedInvite(t, b, mintMail(t, a))
	r := pendingJoinRequest(t, b, capability, "")
	v, err := b.dispatchTest(ctx, r)
	requireNoError(t, err)
	out, ok := v.(map[string]string)
	if !ok || len(out) != 1 || out["state"] != "waiting_inviter" {
		t.Fatal("expected a pending claim without a peer or a secret")
	}
	if _, err = b.dispatchTest(ctx, r); localipc.PublicError(err).Code != "no_owner_invitation" {
		t.Fatal("paste reused")
	}
	for _, d := range []*Daemon{b, a, b, a, b, b, a} {
		requireNoError(t, d.Sync(ctx))
	}
	id := mailLetter(t, a, b)
	requireNoError(t, b.Sync(ctx))
	v, err = b.dispatchTest(ctx, localipc.Request{Method: "adapter.poll", Instance: b.claudeBinding.Instance})
	requireNoError(t, err)
	live, ok := v.(adapterEvent)
	if !ok || live.Type != "live" || live.MessageID != id {
		t.Fatal("wrong Claude frame")
	}
}
