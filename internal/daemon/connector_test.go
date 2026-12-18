package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/temirlankasen/tessaro/internal/adapters/orca"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

type botProbe struct {
	sent []orca.Message
	fail bool
}

func (*botProbe) Check(context.Context, orca.Binding) error { return nil }
func (f *botProbe) Send(_ context.Context, _ orca.Binding, msg orca.Message) (orca.Acceptance, error) {
	f.sent = append(f.sent, msg)
	if f.fail {
		return orca.Acceptance{}, errors.New("unknown")
	}
	return orca.Acceptance{ID: "msg_test", Chat: "chat_test"}, nil
}

func botPair(t *testing.T, strong bool) (*Daemon, *Daemon, *botProbe) {
	t.Helper()
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b := mailClient(t, m), mailClient(t, m)
	b.state.Orca = &orca.Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture", Coauthor: strong}
	probe := &botProbe{}
	b.bot = probe
	link := mintMail(t, b)
	if _, err := a.join(t.Context(), link); err != nil {
		t.Fatal(err)
	}
	for _, side := range []*Daemon{a, b, a, b, a, a, b} {
		requireNoError(t, side.Sync(t.Context()))
	}
	if len(b.peers()) != 1 || b.peers()[0].State != "connected" {
		t.Fatal("bot hello")
	}
	return a, b, probe
}

func TestOrcaDefaultInformNeverWakes(t *testing.T) {
	a, b, f := botPair(t, false)
	ctx := t.Context()
	id := peerID(b.state.Chain)
	if _, err := a.send(ctx, localipc.Request{Peer: id, Kind: "coauthor", Body: "forbidden"}); err == nil {
		t.Fatal("upgraded inform")
	}
	if _, err := a.send(ctx, localipc.Request{Peer: id, Kind: "inform", Body: "secret marker"}); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, b.Sync(ctx))
	requireNoError(t, b.Sync(ctx))
	if len(f.sent) != 1 || f.sent[0].Wake || f.sent[0].Text != "" {
		t.Fatal("inform invoked bot or exposed body")
	}
}

func TestOrcaUnknownSubmitIsNotRepeated(t *testing.T) {
	a, b, f := botPair(t, true)
	f.fail = true
	id := mailLetter(t, a, b)
	if b.Sync(t.Context()) == nil {
		t.Fatal("unknown treated as success")
	}
	requireNoError(t, b.Sync(t.Context()))
	r, err := b.db.Receipt(t.Context(), id)
	if err != nil || r.Stage != "in_doubt" || len(f.sent) != 1 || !f.sent[0].Wake {
		t.Fatal(r.Stage, err)
	}
}
func TestOrcaAcceptanceNotModelInput(t *testing.T) {
	a, b, f := botPair(t, true)
	id := mailLetter(t, a, b)
	requireNoError(t, b.Sync(t.Context()))
	r, err := b.db.Receipt(t.Context(), id)
	if err != nil || r.Stage != "adapter_accepted" || r.NativeInputID != "msg_test" || len(f.sent) != 1 {
		t.Fatal(r.Stage, err)
	}
	requireNoError(t, a.Sync(t.Context()))
	remote, err := a.db.Receipt(t.Context(), id)
	if err != nil || remote.NativeInputID != "" || remote.Stage != "adapter_accepted" {
		t.Fatal(remote.Stage, err)
	}
}

func TestOrcaOwnerJoinTextEnforcesInform(t *testing.T) {
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b := mailClient(t, m), mailClient(t, m)
	b.state.Orca = &orca.Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture"}
	b.state.Label = b.state.Orca.Session()
	r := localipc.Request{Method: "join.text", InvitationText: mintMail(t, a), Session: b.state.Label, Scope: "coauthor"}
	if _, err := b.dispatchTest(t.Context(), r); err == nil {
		t.Fatal("accepted a different scope")
	}
	r.Scope = "inform"
	if _, err := b.dispatchTest(t.Context(), r); err != nil {
		t.Fatal(err)
	}
}

type terminalProbe struct {
	botProbe
	current orca.Binding
}

func (p *terminalProbe) Check(_ context.Context, b orca.Binding) error {
	if b != p.current {
		return orca.ErrUnavailable
	}
	return nil
}

func TestOrcaRebindOnlyReplacesTerminalInPinnedRun(t *testing.T) {
	_, b, _ := botPair(t, true)
	old := *b.state.Orca
	want := old
	want.From = "term_other"
	p := &terminalProbe{current: want}
	b.bot = p
	r := localipc.Request{Method: "orca.rebind", Session: b.state.Label, Body: want.From}
	p.current.Run = "run_foreign"
	if _, err := b.dispatchTest(t.Context(), r); err == nil || *b.state.Orca != old {
		t.Fatal("cross-run rebind")
	}
	p.current = want
	if _, err := b.dispatchTest(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	saved, err := loadState(b.options.StateDir, b.sealer)
	if err != nil || *saved.Orca != want || len(saved.Peers) != 1 {
		t.Fatal("lost identity", err)
	}
	r.Body = "orca_session_id:bot_chat"
	p.current.From = r.Body
	if _, err = b.dispatchTest(t.Context(), r); err == nil || *b.state.Orca != want {
		t.Fatal("rebound to a chat")
	}
}
