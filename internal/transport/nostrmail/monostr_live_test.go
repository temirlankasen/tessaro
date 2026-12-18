//go:build nostrlive

package nostrmail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"fiatjaf.com/nostr"
)

// TestMonostrAuthDiagnostic makes one WSS connection, with no EVENT writes.
// It never prints the disposable public address, challenge or operator text.
func TestMonostrAuthDiagnostic(t *testing.T) {
	if os.Getenv("CI") != "" || os.Getenv("TESSARO_LIVE") != "monostr-auth" {
		t.Skip("explicit one-shot diagnostic")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	key := nostr.Generate()
	trace := &liveTrace{attempts: 3}
	err := connectSocket(ctx, "relay.monostr.com", key, limits{}, func(w *wire) error {
		trace.socket = w.socket
		w.socket = trace
		req := fmt.Appendf(nil, `["REQ","live",{"kinds":[1059],"#p":["%s"],"limit":1}]`, key.Public().Hex())
		return w.request(ctx, req, "live", func(nostr.Event) {})
	})
	code := "readable"
	switch {
	case errors.Is(err, errAuthRejected):
		code = "auth_rejected"
	case errors.Is(err, errRate):
		code = "rate_limited"
	case err != nil:
		code = "offline"
	}
	t.Logf("result=%s %s sequence=%.48s", code, trace.summary(), trace.sequence)
	if err != nil || trace.ok != 1 || trace.eose != 1 {
		t.Fail()
	}
}
