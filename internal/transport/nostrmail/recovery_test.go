package nostrmail

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

type archive struct {
	scripted
	pages int
}

func (a *archive) write(_ context.Context, b []byte) error {
	var f frame
	if json.Unmarshal(b, &f) != nil {
		return errInvalid
	}
	if f.str(0) == "CLOSE" {
		return nil
	}
	var filter struct {
		Since, Until int64
		Limit        int
	}
	if json.Unmarshal(f[2], &filter) != nil {
		return errInvalid
	}
	a.pages++
	for n, count := filter.Until, 0; n >= filter.Since && count < filter.Limit; n, count = n-1, count+1 {
		a.in = append(a.in, response("EVENT", f.str(1), nostr.Event{Kind: 1059, CreatedAt: nostr.Timestamp(n)}))
	}
	a.in = append(a.in, response("EOSE", f.str(1)))
	return nil
}

func TestMailboxLargeHistoryNewestFirst(t *testing.T) {
	a := &archive{}
	w := wire{socket: a, key: nostr.Generate(), lim: limits{Limit: 128}}
	budget := 64
	got := map[nostr.Timestamp]bool{}
	pagesAtFresh := 0
	err := w.history(t.Context(), 1, 6300, func(e nostr.Event) {
		got[e.CreatedAt] = true
		if e.CreatedAt == 5700 && pagesAtFresh == 0 {
			pagesAtFresh = a.pages
		}
	}, &budget)
	if err != nil || len(got) != 6300 || pagesAtFresh == 0 || pagesAtFresh > 20 {
		t.Fatal(err, len(got), pagesAtFresh)
	}
}

func TestMailboxCursorOverlapAndRetention(t *testing.T) {
	now := time.Now()
	var c historyCursor
	if c.since(now) != now.Add(-9*24*time.Hour).Unix() {
		t.Fatal("cold horizon")
	}
	c.through = now.Unix()
	if c.since(now.Add(time.Hour)) != now.Add(-48*time.Hour-5*time.Minute).Unix() {
		t.Fatal("skew overlap")
	}
	var first nostr.ID
	for i := range 6500 {
		e := nostr.Event{CreatedAt: nostr.Timestamp(i + 1)}
		e.SetID()
		if i == 0 {
			first = e.ID
		}
		c.remember(e.ID, now)
	}
	if !c.known(first, now.Add(time.Minute)) || c.known(first, now.Add(horizon+time.Hour)) {
		t.Fatal("cache cleared or stale")
	}
}

func TestMailboxPartialFailure(t *testing.T) {
	m := New(func() {})
	defer m.Close()
	secret, _ := Generate()
	r := transport.Route{Secret: secret}
	l := &listener{last: time.Now(), frames: make(chan transport.Frame, 1)}
	m.listeners[r] = l
	l.health(operators[0], errPolicy)
	l.health(operators[1], nil)
	if _, err := m.Read(t.Context(), r); err != nil {
		t.Fatal("partial failure stopped sync", err)
	}
	if m.Failures(r)[operators[0]] != "policy_unavailable" {
		t.Fatal("missing operator error")
	}
	l.health(operators[1], errOffline)
	l.health(operators[2], errOffline)
	if _, err := m.Read(t.Context(), r); err == nil {
		t.Fatal("total outage hidden")
	}
	l.health(operators[0], nil)
	if _, err := m.Read(t.Context(), r); err != nil {
		t.Fatal("stale failure", err)
	}
}

func TestMailMissingPartRetryAndBounds(t *testing.T) {
	now := time.Now()
	box := newAssembly()
	raw := make([]byte, chunk+1)
	var first, last []part
	for i := range 33 {
		raw[0] = byte(i)
		parts := split(append([]byte(nil), raw...))
		if i == 0 {
			first = parts
		}
		last = parts
		if got := box.add("sender", parts[0], now); got != nil {
			t.Fatal("partial")
		}
	}
	if len(box) != 32 || box.add("sender", last[1], now) != nil {
		t.Fatal("assembly budget")
	}
	if got := box.add("sender", first[1], now.Add(time.Second)); len(got) != len(raw) {
		t.Fatal("retry did not complete")
	}
	if got := box.add("sender", last[1], now.Add(16*time.Minute)); got != nil || len(box) != 1 {
		t.Fatal("stale parts retained")
	}
}

func TestMailOperatorBytesAreOpaque(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	marker := "private-session-marker"
	e, err := wrap(a, b.Public(), split([]byte(marker))[0])
	if err != nil {
		t.Fatal(err)
	}
	socket := &scripted{in: []frame{response("OK", "last", true, "")}}
	w := wire{socket: socket, host: operators[1], key: a}
	if err = w.publish(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{marker, a.Hex(), b.Hex(), a.Public().Hex()} {
		if bytes.Contains(socket.out[0], []byte(secret)) {
			t.Fatal("operator received private data")
		}
	}
}
