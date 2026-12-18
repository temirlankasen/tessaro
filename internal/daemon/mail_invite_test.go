package daemon

import (
	"bytes"
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/invite"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func mailClient(t *testing.T, m *fake.Mail) *Daemon {
	t.Helper()
	dir := stateDir(t)
	if _, err := Initialize(t.Context(), InitOptions{StateDir: dir, SessionLabel: "explicit", FilePermissions: true}); err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), Options{StateDir: dir, MailOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	mailbox, ok := d.mail.(*nostrmail.Mailbox)
	if !ok {
		t.Fatal("default mailbox missing")
	}
	mailbox.Close()
	d.mail = m
	t.Cleanup(func() {
		if closeErr := d.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return d
}
func mintMail(t *testing.T, d *Daemon) string {
	t.Helper()
	v, err := d.createInvite(t.Context(), localipc.Request{})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := v.(map[string]any)
	if !ok {
		t.Fatal("invite result")
	}
	raw, ok := r["url"].(string)
	if !ok || !strings.HasPrefix(raw, "https://tessaro.invalid/i/") || !strings.Contains(raw, "#v=2&") || len(raw) > invite.MaxLinkBytes {
		t.Fatal("link")
	}
	return raw
}

func TestMailInvitationSleepingAndSingleUse(t *testing.T) {
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b, c := mailClient(t, m), mailClient(t, m), mailClient(t, m)
	raw := mintMail(t, a)
	ctx := t.Context()
	for _, bad := range []string{raw + "&v=2", raw + "&extra=x", strings.Replace(raw, "tessaro.invalid", "evil.invalid", 1), strings.Replace(raw, "#v=2", "#v=1", 1), strings.Replace(raw, "&ops=123", "&ops=321", 1), raw + ";"} {
		if _, err := invite.ParseLink(bad); err == nil {
			t.Fatal("invalid v2 accepted")
		}
	}
	for _, d := range []*Daemon{b, c} {
		res, err := d.join(ctx, raw)
		r, ok := res.(map[string]string)
		if err != nil || !ok || r["state"] != "waiting_inviter" || len(d.state.Peers) != 0 {
			t.Fatal("sleeping inviter", err)
		}
		if err = d.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.Sent) != 2 {
		t.Fatal("requests", len(m.Sent))
	}
	for _, d := range []*Daemon{a, b, c, a, b, c, a, b, c, a} {
		if err := d.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.state.Peers) != 1 {
		t.Fatal("single-use lost", len(a.state.Peers))
	}
	var winner *Daemon
	for _, d := range []*Daemon{b, c} {
		if p := a.state.Peers[peerID(d.state.Chain)]; p != nil && p.connected() && d.state.Peers[peerID(a.state.Chain)].connected() {
			winner = d
		}
	}
	if winner == nil {
		t.Fatal("no signed hello")
	}
	if _, err := a.send(ctx, localipc.Request{Kind: "coauthor", Peer: peerID(winner.state.Chain), Body: "synthetic"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*Daemon{winner, a} {
		if err := d.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	items, err := winner.db.ListInbox(ctx, 5)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
}

func TestMailInvitationLostHelloAndRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
		a, b := mailClient(t, m), mailClient(t, m)
		raw := mintMail(t, a)
		link, err := invite.ParseLink(raw)
		if err != nil {
			t.Fatal(err)
		}
		i := a.state.Issued[link.ID()]
		ctx := t.Context()
		if _, err = b.join(ctx, raw); err != nil {
			t.Fatal(err)
		}
		for _, d := range []*Daemon{b, a, b} {
			if err = d.Sync(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if revoke {
			if _, err = a.revokeInvite(ctx, link.ID()); err != nil {
				t.Fatal(err)
			}
			if err = a.Sync(ctx); err != nil || len(a.state.Peers) != 0 {
				t.Fatal("revoked invite admitted", err)
			}
			continue
		}
		if err = a.Sync(ctx); err != nil || len(m.Sent) != 1 {
			t.Fatal("no response", err, len(m.Sent))
		}
		response := m.Sent[0]
		m.Sent = nil
		i.nextSend = 0
		if err = a.Sync(ctx); err != nil || len(m.Sent) != 1 || !bytes.Equal(response.Body, m.Sent[0].Body) {
			t.Fatal("changed response", err)
		}
		for _, d := range []*Daemon{b, b, a} {
			if err = d.Sync(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !i.Sent {
			t.Fatal("lost handshake")
		}
	}
}
