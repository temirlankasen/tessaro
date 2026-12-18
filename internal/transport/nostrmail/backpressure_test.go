package nostrmail

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

func TestFullMailboxNeverPretendsToStart(t *testing.T) {
	m := New(func() {})
	defer m.Close()
	sk, _ := Generate()
	_, pk := Generate()
	r := transport.Route{Secret: sk, Remote: pk}
	for i := range 12 {
		m.sends[job{r, fmt.Sprint(i)}] = &publication{}
	}
	for _, send := range []sendFuncForTest{m.Publish, m.PublishControl} {
		if n, err := send(t.Context(), r, []byte("synthetic")); err == nil || n != 0 || len(m.sends) != 12 {
			t.Fatalf("full scheduler returned %d %v", n, err)
		}
	}
}

type sendFuncForTest func(context.Context, transport.Route, []byte) (int, error)

type slowSocket struct{ scripted }

func (s *slowSocket) next(ctx context.Context) (frame, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(s.in) == 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.scripted.next(ctx)
}
func TestListenSlowArchiveConsumer(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	s := new(slowSocket)
	s.in = append(s.in, response("EOSE", "live"))
	for i := range 72 {
		e, err := wrap(a, b.Public(), split([]byte{byte(i)})[0])
		if err != nil {
			t.Fatal(err)
		}
		s.in = append(s.in, response("EVENT", "h1", e))
	}
	s.in = append(s.in, response("EOSE", "h1"))
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		m := New(func() {})
		defer m.Close()
		defer cancel()
		l := &listener{box: newAssembly(), frames: make(chan transport.Frame, 64)}
		attempts := 0
		l.dial = func(ctx context.Context, h string, key nostr.SecretKey, run func(*wire) error) error {
			attempts++
			return run(&wire{host: h, key: key, socket: s})
		}
		m.work.Go(func() { l.listen(ctx, operators[1], b, a.Public().Hex(), m) })
		time.Sleep(55 * time.Second)
		if len(l.frames) != 64 {
			t.Fatalf("buffer not saturated: %d", len(l.frames))
		}
		for i := range 72 {
			select {
			case f := <-l.frames:
				if len(f.Body) != 1 || int(f.Body[0]) != i {
					t.Fatal("bad order")
				}
			case <-time.After(time.Second):
				t.Fatalf("archive stopped at %d", i)
			}
		}
		synctest.Wait()
		if attempts != 1 || len(s.in) != 0 {
			t.Fatal("unexpected retry", attempts)
		}
		if l.verified[operators[1]] != 72 {
			t.Fatal("missing per-operator event evidence")
		}
	})
}
