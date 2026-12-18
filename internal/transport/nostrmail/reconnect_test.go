package nostrmail

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

func TestListenerNetworkRecoveryAndOpenReset(t *testing.T) {
	key := nostr.Generate()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		m := New(func() {})
		defer m.Close()
		defer cancel()
		l := new(listener)
		var times []time.Time
		l.dial = func(ctx context.Context, host string, key nostr.SecretKey, run func(*wire) error) error {
			times = append(times, time.Now())
			switch len(times) {
			case 9:
				// WSS and subscription succeeded, but the history read failed.
				return run(&wire{key: key, host: host, socket: &scripted{in: []frame{response("EOSE", "live")}}})
			case 10:
				cancel()
			}
			return errOffline
		}
		m.work.Go(func() { l.listen(ctx, operators[1], key, "", m) })
		<-ctx.Done()
		synctest.Wait()
		for i := 1; i < len(times); i++ {
			delay := times[i].Sub(times[i-1])
			if delay > 10*time.Second || i == 9 && delay != 5*time.Second || i == 2 && delay <= 5*time.Second {
				t.Errorf("attempt %d waited %v", i+1, delay)
			}
		}
	})
}

func TestListenRejectAuthAndRecovery(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	r := transport.Route{Secret: a.Hex(), Remote: b.Public().Hex()}
	raw := []byte("synthetic")
	send := func(context.Context, string, []nostr.Event) error { return nil }
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		m := New(func() {})
		defer m.Close()
		defer cancel()
		if m.fill(ctx, r, raw, time.Now(), send) != 3 {
			t.Fatal("initial copies")
		}
		l := new(listener)
		var calls atomic.Int32
		l.dial = func(ctx context.Context, host string, key nostr.SecretKey, run func(*wire) error) error {
			second := calls.Add(1) > 1
			s := &scripted{in: []frame{response("AUTH", "hello"), response("CLOSED", "live", "auth-required"), response("OK", "last", second, "synthetic")}}
			if second {
				s.in = append(s.in, response("EOSE", "live"), response("EOSE", "h1"))
			}
			return run(&wire{key: key, host: host, socket: s})
		}
		m.work.Go(func() { l.listen(ctx, operators[2], a, r.Remote, m) })
		synctest.Wait()
		if n := m.ConfirmedCopies(r, digest(raw)); n != 2 {
			t.Fatal("AUTH refusal still counted", n)
		}
		time.Sleep(59 * time.Second)
		if calls.Load() != 1 {
			t.Fatal("retried too early")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if calls.Load() != 2 || m.fill(ctx, r, raw, time.Now(), send) != 3 {
			t.Fatal("read did not restore eligibility")
		}
	})
}

func TestSignalCannotSpendReservedCapacity(t *testing.T) {
	m := New(func() {})
	defer m.Close()
	key, _ := Generate()
	_, address := Generate()
	r := transport.Route{Secret: key, Remote: address}
	for i := range 10 {
		m.sends[job{r, string(rune('a' + i))}] = &publication{}
	}
	if _, err := m.PublishSignal(t.Context(), r, []byte("s"), time.Now().Unix()+120); !errors.Is(err, transport.ErrBusy) {
		t.Fatal(err)
	}
}
