package nostrmail

import (
	"context"
	"errors"
	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
	"testing"
	"time"
)

func TestAuthRejectionByExactID(t *testing.T) {
	w := wire{host: operators[2], key: nostr.Generate(), socket: &scripted{in: []frame{response("AUTH", "current"), response("CLOSED", "live", "auth-required: sign in"), response("OK", "last", false, "error: relay needs serviceUrl to be configured before AUTH can work")}}}
	if err := w.request(t.Context(), []byte(`["REQ","live",{}]`), "live", nil); !errors.Is(err, errAuthRejected) {
		t.Fatal("auth rejection not distinguished", err)
	}
	l := &listener{}
	l.health(operators[2], errAuthRejected)
	if l.failed[operators[2]] != "auth_rejected" {
		t.Fatal("missing operator state")
	}
}
func TestAuthPauseExcludesCachedCopies(t *testing.T) {
	m := New(func() {})
	defer m.Close()
	secret, _ := Generate()
	_, address := Generate()
	r := transport.Route{Secret: secret, Remote: address}
	send := func(context.Context, string, []nostr.Event) error { return nil }
	now := time.Now()
	if n := m.fill(t.Context(), r, []byte("one"), now, send); n != 3 {
		t.Fatal(n)
	}
	host := operators[2]
	for i := range 9 {
		m.rejectAuth(host, now)
		delay := m.backoff(host, now)
		if delay < time.Minute || i >= 7 && delay < time.Hour {
			t.Fatal("auth retry too soon", delay)
		}
		if n := m.fill(t.Context(), r, []byte("one"), now, send); n != 2 {
			t.Fatal("stale acceptance after AUTH refusal", n)
		}
		now = now.Add(delay)
	}
	if n := m.fill(t.Context(), r, []byte("two"), now, send); n != 2 {
		t.Fatal("read never recovered", n)
	}
	m.readable(host)
	if n := m.fill(t.Context(), r, []byte("two"), now, send); n != 3 {
		t.Fatal("no recovery", n)
	}
}
func TestAuthReasonClass(t *testing.T) {
	for text, want := range map[string]string{
		"error: relay needs serviceUrl to be configured before AUTH can work": "service_url_missing",
		"error: incorrect or missing relay tag, expected: hidden":             "relay_tag_mismatch",
		"invalid challenge hidden":                                            "challenge_mismatch",
		"server-secret":                                                       "other",
	} {
		trace := new(readDiagnostics)
		trace.observe(response("OK", "id", false, text))
		if trace.reason != want || trace.denied != 1 {
			t.Fatal("unclassified rejection")
		}
	}
}
