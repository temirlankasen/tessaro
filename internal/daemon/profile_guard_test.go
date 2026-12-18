package daemon

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/transport/fake"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

func TestProfileRequiredBeforeAnyEffect(t *testing.T) {
	d, _ := pairedStores(t)
	for _, profile := range []string{"", ProfileID(d.options.StateDir+"-other", d.state.RelayURL)} {
		for _, method := range []string{"status", "inbox", "inbox.delivered", "stop", "hello", "adapter.open", "adapter.boundary"} {
			_, err := d.Dispatch(t.Context(), localipc.Request{Method: method, Session: d.state.Label, ProfileID: profile})
			if err == nil || localipc.PublicError(err).Code != "conflict" {
				t.Errorf("%s accepted empty or foreign profile: %v", method, err)
			}
		}
	}
	if len(d.capabilities) != 0 {
		t.Fatal("capability granted")
	}
}

func TestDesktopProfileGuardOverRealSocket(t *testing.T) {
	ctx := t.Context()
	base, err := shortRecoveryRuntime()
	requireNoError(t, err)
	t.Cleanup(func() { requireNoError(t, os.RemoveAll(base)) })
	base, err = filepath.EvalSymlinks(base)
	requireNoError(t, err)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "r"))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", base)
	selectProfile := func(name string) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "cfg"+name))
	}
	for _, name := range []string{"A", "B"} {
		selectProfile(name)
		cfg, configErr := DefaultConfigPath()
		requireNoError(t, configErr)
		_, initErr := Initialize(ctx, InitOptions{StateDir: filepath.Join(base, name), ConfigPath: cfg, Desktop: true, SessionLabel: DesktopSession, FilePermissions: true})
		requireNoError(t, initErr)
	}
	selectProfile("A")
	target, err := SelectedClient()
	requireNoError(t, err)
	a, err := Open(ctx, Options{StateDir: filepath.Join(base, "A"), MailOnly: true})
	requireNoError(t, err)
	t.Cleanup(func() { requireNoError(t, a.Close()) })
	original, ok := a.mail.(*nostrmail.Mailbox)
	if !ok {
		t.Fatal("not a mailbox")
	}
	original.Close()
	bus := &fake.Mail{Copies: 3, Public: nostrmail.Public}
	a.mail = bus
	sender := mailClient(t, bus)
	_, err = sender.join(ctx, mintMail(t, a))
	requireNoError(t, err)
	for _, d := range []*Daemon{sender, a, sender, a, sender, sender, a} {
		requireNoError(t, d.Sync(ctx))
	}
	mid := botLetter(t, sender, a, "inform", "private-to-A")
	requireNoError(t, a.Sync(ctx))
	srv, err := localipc.Listen(target.RuntimeDir)
	requireNoError(t, err)
	run, cancel := context.WithCancel(ctx)
	a.cancel = cancel
	done := make(chan error, 1)
	go func() { done <- srv.Serve(run, a.Dispatch) }()
	t.Cleanup(func() { cancel(); requireNoError(t, <-done); requireNoError(t, srv.Close()) })
	selectProfile("B")
	other, err := SelectedClient()
	requireNoError(t, err)
	if other.RuntimeDir == target.RuntimeDir || other.ProfileID == target.ProfileID {
		t.Fatal("shared socket or profile")
	}
	req := localipc.Request{Session: DesktopSession, Method: "inbox"}
	if raw, callErr := other.Call(ctx, req); callErr == nil || len(raw) != 0 {
		t.Fatal("offline B read A")
	}
	// Even a copied pointer must not turn the other profile into an authorized caller.
	other.RuntimeDir = target.RuntimeDir
	for _, id := range []string{other.ProfileID, ""} {
		other.ProfileID = id
		for _, method := range []string{"inbox", "inbox.delivered", "stop"} {
			req.Method, req.MessageID = method, mid
			if data, callErr := other.Call(ctx, req); len(data) != 0 || callErr == nil || localipc.PublicError(callErr).Code != "conflict" {
				t.Fatalf("wrong profile admitted for %s: %v", method, callErr)
			}
		}
	}
	rec, err := a.db.Receipt(ctx, mid)
	if err != nil || rec.Stage != "receiver_stored" || run.Err() != nil {
		t.Fatal("foreign request had effects", err)
	}
	data, err := target.Call(ctx, localipc.Request{Session: DesktopSession, Method: "inbox"})
	if err != nil || !bytes.Contains(data, []byte("private-to-A")) {
		t.Fatal("A lost access", err)
	}
}
