package nostrmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
)

func TestWrapMissingPartAndForgery(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	raw := bytes.Repeat([]byte("X"), protocol.MaxPacket)
	parts := split(raw)
	if len(parts) != 33 || len(split(raw[:4096])) != 1 || len(split(append(raw, 0))) != 0 {
		t.Fatal("bounds")
	}
	box := newAssembly()
	for i, piece := range slices.Backward(parts) {
		e, err := wrap(a, b.Public(), piece)
		if err != nil || bytes.Contains([]byte(e.String()), raw[:32]) {
			t.Fatal("wrap", err)
		}
		if _, _, err = open(e, b, nostr.Generate().Public().Hex()); err == nil {
			t.Fatal("wrong peer")
		}
		bad := e
		bad.Sig[0] ^= 1
		if _, _, err = open(bad, b, ""); err == nil {
			t.Fatal("bad signature")
		}
		p, author, err := open(e, b, a.Public().Hex())
		if err != nil {
			t.Fatal(err)
		}
		got := box.add(author, p, time.Now())
		if i > 0 && got != nil || i == 0 && !bytes.Equal(got, raw) {
			t.Fatal("partial or damaged packet")
		}
	}
	parts[0].Data[0] ^= 1
	for _, p := range parts {
		if box.add(a.Public().Hex(), p, time.Now()) != nil {
			t.Fatal("hash")
		}
	}
}

func TestPublishOnlyCompleteCopies(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	sent := make(chan string, 3)
	copies := replicate(t.Context(), transport.Route{Secret: a.Hex(), Remote: b.Public().Hex()}, make([]byte, 4097), func(_ context.Context, host string, events []nostr.Event) error {
		if len(events) != 2 {
			return errInvalid
		}
		sent <- events[0].ID.Hex()
		if host == operators[0] {
			return errInvalid
		}
		return nil
	})
	if copies != 2 || len(sent) != 3 {
		t.Fatal(copies)
	}
	unique := map[string]bool{}
	for range 3 {
		unique[<-sent] = true
	}
	if len(unique) != 3 {
		t.Fatal("operators received the same outer wrapper")
	}
}

type scripted struct {
	in  []frame
	out [][]byte
}

func (s *scripted) write(_ context.Context, b []byte) error { s.out = append(s.out, b); return nil }
func (s *scripted) next(_ context.Context) (frame, error) {
	if len(s.in) == 0 {
		return nil, errors.New("empty")
	}
	f := s.in[0]
	s.in = s.in[1:]
	if f.str(1) == "last" {
		var msg []json.RawMessage
		var e nostr.Event
		if json.Unmarshal(s.out[len(s.out)-1], &msg) != nil || json.Unmarshal(msg[1], &e) != nil {
			return nil, errInvalid
		}
		id, err := json.Marshal(e.ID.Hex())
		if err != nil {
			return nil, err
		}
		f[1] = id
	}
	return f, nil
}
func response(fields ...any) frame {
	f := make(frame, len(fields))
	for i, v := range fields {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		f[i] = b
	}
	return f
}

func TestChallengeBoundToSocketAndFalseOK(t *testing.T) {
	key := nostr.Generate()
	for _, delayed := range []bool{false, true} {
		s := &scripted{in: []frame{response("AUTH", "random"), response("OK", "last", true, ""), response("EOSE", "x")}}
		if delayed {
			s.in = append([]frame{response("CLOSED", "x", "auth-required: please")}, s.in...)
		}
		w := wire{socket: s, host: operators[0], key: key}
		if err := w.request(t.Context(), []byte(`["REQ","x",{}]`), "x", nil); err != nil {
			t.Fatal(err)
		}
		if len(s.out) != 3 || !bytes.Contains(s.out[1], []byte("wss://auth.nostr1.com/")) || !bytes.Contains(s.out[1], []byte(key.Public().Hex())) {
			t.Fatal("auth binding")
		}
		if w.auth(t.Context(), "random", "") == nil {
			t.Fatal("reused challenge")
		}
	}
	for _, bad := range []frame{response("OK", "different", true, ""), response("OK", "last", false, "rate-limited:")} {
		e, err := wrap(key, nostr.Generate().Public(), split([]byte("test"))[0])
		if err != nil {
			t.Fatal(err)
		}
		w := wire{socket: &scripted{in: []frame{bad}}, host: operators[1], key: key}
		if w.publish(t.Context(), e) == nil {
			t.Fatal("false OK")
		}
	}
}

func TestOverlappingHistoryAndLive(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	e, err := wrap(a, b.Public(), split([]byte("x"))[0])
	if err != nil {
		t.Fatal(err)
	}
	s := &scripted{in: []frame{response("EVENT", "live", e), response("EVENT", "h1", e), response("EOSE", "h1"), response("EOSE", "h2"), response("EOSE", "h3")}}
	w := wire{socket: s, host: operators[0], key: b, lim: limits{Limit: 1}}
	page, n := 0, 0
	if err = w.history(t.Context(), 0, 20, func(nostr.Event) { n++ }, &page); err != nil || page != 3 || n != 2 {
		t.Fatal(err, page, n)
	}
	if !bytes.Contains(s.out[2], []byte(`"since":10`)) || !bytes.Contains(s.out[4], []byte(`"until":10`)) {
		t.Fatal("no overlap")
	}
	if _, err = policy(t.Context(), "untrusted.invalid"); err == nil {
		t.Fatal("unknown operator")
	}
}

// A challenge can cross the tail of the first, unauthenticated subscription.
// Only the EOSE for the new subscription proves that its history is complete.
func TestMailChallengeCrossesEOSE(t *testing.T) {
	key := nostr.Generate()
	for _, tail := range []frame{response("EOSE", "first"), response("CLOSED", "first", "auth-required: please"), response("CLOSED", "first", "restricted: sign in")} {
		s := &scripted{in: []frame{response("AUTH", "current"), tail, response("OK", "last", true, ""), response("EOSE", "first")}}
		w := wire{socket: s, key: key, host: operators[1]}
		if err := w.request(t.Context(), []byte(`["REQ","first",{}]`), "first", nil); err != nil || len(s.in) != 0 {
			t.Fatal("auth lost a concurrent subscription response", err)
		}
	}
}

func TestClosedCannotAuthorize(t *testing.T) {
	for _, f := range []frame{response("CLOSED", "other", "restricted"), response("CLOSED", "first", "rate-limited: retry"), response("OK", "wrong", true, "")} {
		s := &scripted{in: []frame{response("AUTH", "current"), f, response("OK", "last", true, ""), response("EOSE", "first")}}
		w := wire{socket: s, key: nostr.Generate(), host: operators[2]}
		if err := w.request(t.Context(), []byte(`["REQ","first",{}]`), "first", nil); err == nil {
			t.Fatal("unmatched or throttled login accepted")
		}
	}
}
