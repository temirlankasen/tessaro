package nostrmail

import (
	"context"
	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
	"slices"
	"sync"
	"testing"
)

func TestOperatorSelection(t *testing.T) {
	key, _ := Generate()
	_, remote := Generate()
	r := transport.Route{Secret: key, Remote: remote, Operators: "134"}
	var mu sync.Mutex
	var hosts []string
	n := replicate(t.Context(), r, []byte("x"), func(_ context.Context, host string, _ []nostr.Event) error {
		mu.Lock()
		defer mu.Unlock()
		hosts = append(hosts, host)
		return nil
	})
	if n != 3 || !slices.Contains(hosts, fourthOperator) || slices.Contains(hosts, operators[1]) {
		t.Fatal(hosts)
	}
	r.Operators = "https://arbitrary.invalid"
	if n = replicate(t.Context(), r, []byte("x"), func(context.Context, string, []nostr.Event) error { panic("unexpected dial") }); n != 0 {
		t.Fatal(n)
	}
}
