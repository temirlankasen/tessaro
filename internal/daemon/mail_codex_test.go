package daemon

import (
	"testing"

	"github.com/temirlankasen/tessaro/internal/adapters/codex"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestCodexMailboxPinnedQueueAndUnknownAck(t *testing.T) {
	ctx := t.Context()
	m := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a, b := mailClient(t, m), mailClient(t, m)
	f := &nativeFixture{thread: "019edaa1-2222-7222-8222-222222222222"}
	b.native = f
	binding, err := f.Bind(ctx, f.thread)
	requireNoError(t, err)
	b.state.Codex, b.state.Label = &binding, f.thread
	if _, err = a.join(ctx, mintMail(t, b)); err != nil {
		t.Fatal(err)
	}
	for _, side := range []*Daemon{a, b, a, b, a, a, b} {
		requireNoError(t, side.Sync(ctx))
	}
	id := mailLetter(t, a, b)
	f.failure = "stale"
	if b.Sync(ctx) == nil || len(f.ids) != 0 {
		t.Fatal("submitted to a stale thread")
	}
	f.failure = "in_doubt"
	if b.Sync(ctx) == nil || len(f.ids) != 1 || f.ids[0] != id {
		t.Fatal("missing ambiguous submission")
	}
	f.failure = ""
	requireNoError(t, b.Sync(ctx))
	r, err := b.db.Receipt(ctx, id)
	if err != nil || r.Stage != "in_doubt" || len(f.ids) != 1 {
		t.Fatal("replayed native submit or lost uncertainty")
	}
	if _, err = b.dispatchTest(ctx, localipc.Request{Method: "hello", Session: f.thread, NativeThread: "foreign"}); err == nil {
		t.Fatal("changed thread")
	}
}

func TestCodexDoesNotAdvertisePasteOnVerifiedHook(t *testing.T) {
	d := &Daemon{hookVerified: 1}
	d.state.Codex = &codex.Binding{ThreadID: "thread"}
	if d.hookState() != "terminal_only" {
		t.Fatal("inform hook advertised as invitation hook")
	}
}
