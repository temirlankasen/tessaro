package daemon

import (
	"context"
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestDesktopInformManualReadNoTurn(t *testing.T) {
	ctx := t.Context()
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a := mailClient(t, m)
	dir := stateDir(t)
	o := InitOptions{Desktop: true, StateDir: dir, SessionLabel: DesktopSession, FilePermissions: true}
	st, err := Initialize(ctx, o)
	requireNoError(t, err)
	if st.Binding != "desktop_mailbox" || len(st.SupportedScopes) != 1 || st.SupportedScopes[0] != "inform" {
		t.Fatal("misleading binding")
	}
	b, err := Open(ctx, Options{StateDir: dir, MailOnly: true})
	requireNoError(t, err)
	t.Cleanup(func() { requireNoError(t, b.Close()) })
	mailbox, valid := b.mail.(*nostrmail.Mailbox)
	if !valid {
		t.Fatal("missing mailbox")
	}
	mailbox.Close()
	b.mail = m
	var notices int
	b.desktopNotice = func(context.Context) error { notices++; return nil }
	if _, err = b.dispatchTest(ctx, localipc.Request{Method: "adapter.open", NativeSession: "11111111-1111-4111-8111-111111111111", NativeSocket: "/tmp/claude.sock", RuntimeVersion: "2.1.306", Provider: "gateway"}); err == nil {
		t.Fatal("mailbox acquired a native Claude binding")
	}
	_, err = a.join(ctx, mintMail(t, b))
	requireNoError(t, err)
	for _, side := range []*Daemon{a, b, a, b, a, a, b} {
		requireNoError(t, side.Sync(ctx))
	}
	peer := peerID(b.state.Chain)
	if _, err = a.send(ctx, localipc.Request{Peer: peer, Kind: "coauthor", Body: "never"}); err == nil {
		t.Fatal("upgraded scope")
	}
	_, err = a.send(ctx, localipc.Request{Peer: peer, Kind: "inform", Body: "literal"})
	requireNoError(t, err)
	requireNoError(t, b.Sync(ctx))
	requireNoError(t, b.Sync(ctx))
	v, err := b.dispatchTest(ctx, localipc.Request{Method: "inbox", Session: DesktopSession})
	requireNoError(t, err)
	page, ok := v.(InboxPage)
	if notices != 1 || !ok || len(page.Messages) != 1 || page.Messages[0].BodyUTF8 != "literal" || page.Messages[0].Stage != "offered" {
		t.Fatal("unexpected notice or body")
	}
	id := page.Messages[0].MessageID
	_, err = b.inboxDelivered(ctx, id)
	requireNoError(t, err)
	item, err := b.db.Inbox(ctx, id)
	if err != nil || item.State != "delivered" {
		t.Fatal("missing explicit read")
	}
	_, err = b.dispatchTest(ctx, localipc.Request{Method: "reply", Session: DesktopSession, MessageID: id, Body: "approved"})
	requireNoError(t, err)
	requireNoError(t, a.Sync(ctx))
	v, err = a.inbox(ctx, "")
	requireNoError(t, err)
	page, ok = v.(InboxPage)
	if !ok || len(page.Messages) != 1 || page.Messages[0].BodyUTF8 != "approved" {
		t.Fatal("missing explicit reply")
	}
}

func TestDesktopCannotBeSelectedByLabelAlone(t *testing.T) {
	for _, o := range []InitOptions{{SessionLabel: "claude-desktop"}, {Desktop: true, SessionLabel: "other"}, {Desktop: true, SessionLabel: "claude-desktop", CodexThreadID: "other"}} {
		o.StateDir, o.FilePermissions = stateDir(t), true
		if _, err := Initialize(t.Context(), o); err == nil {
			t.Fatal("ambiguous desktop binding")
		}
	}
}
