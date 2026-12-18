package nostrmail

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

func TestMailSelectiveReplicationAndQuota(t *testing.T) {
	m := New(func() {})
	defer m.Close()
	secret, _ := Generate()
	_, remote := Generate()
	r := transport.Route{Secret: secret, Remote: remote}
	hits := map[string]int{}
	var mu sync.Mutex
	send := func(_ context.Context, host string, _ []nostr.Event) error {
		mu.Lock()
		defer mu.Unlock()
		hits[host]++
		if hits[host] == 1 {
			switch host {
			case operators[1]:
				return errOffline
			case operators[2]:
				return errRate
			}
		}
		return nil
	}
	now := time.Now()
	body := []byte("synthetic")
	if n := m.fill(t.Context(), r, body, now, send); n != 1 {
		t.Fatal(n)
	}
	if n := m.fill(t.Context(), r, body, now.Add(10*time.Second), send); n != 2 {
		t.Fatal(n)
	}
	if hits[operators[0]] != 1 || hits[operators[1]] != 2 || hits[operators[2]] != 1 {
		t.Fatal(hits)
	}
	if n := m.fill(t.Context(), r, body, now.Add(2*time.Minute), send); n != 3 {
		t.Fatal(n)
	}
	if n := m.fill(t.Context(), r, body, now.Add(time.Hour), send); n != 3 || hits[operators[0]] != 1 || hits[operators[1]] != 2 || hits[operators[2]] != 2 {
		t.Fatal(n, hits)
	}
	if n := m.fill(t.Context(), r, body, now.Add(8*time.Hour), send); n != 3 || hits[operators[0]] != 2 {
		t.Fatal(n, hits)
	}
}

func TestMailRateNotice(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	e, err := wrap(a, b.Public(), split([]byte("x"))[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []frame{response("NOTICE", "rate-limited: slow down"), response("OK", "last", false, "rate-limited: try later")} {
		w := wire{socket: &scripted{in: []frame{f}}, host: operators[1], key: a}
		if err = w.publish(t.Context(), e); !errors.Is(err, errRate) {
			t.Fatal(err)
		}
	}
}
