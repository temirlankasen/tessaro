//go:build nostrlive

package nostrmail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

// TestLiveSynthetic uses two separate processes. Stdin/stdout are private
// coordination pipes for one-time public addresses and readiness only.
// Each side generates its own key. Payload and digest travel solely by WSS.
func TestLiveSynthetic(t *testing.T) {
	role := os.Getenv("TESSARO_ROLE")
	if !liveEnabled(os.Getenv("CI"), os.Getenv("TESSARO_LIVE"), role) {
		t.Skip("explicit two-network opt-in only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	key := nostr.Generate()
	m := New(func() {})
	defer m.Close()
	input := bufio.NewScanner(os.Stdin)
	if role == "receiver" {
		fmt.Println(key.Public().Hex())
	}
	if !input.Scan() || !Valid(input.Text()) {
		t.Fatal("missing test peer")
	}
	route := transport.Route{Secret: key.Hex(), Remote: input.Text()}
	publish := func(data []byte) {
		n := m.fill(ctx, route, data, time.Now(), func(ctx context.Context, host string, events []nostr.Event) error {
			err := m.send(key)(ctx, host, events)
			fmt.Printf("write %s accepted=%t parts=%d\n", host, err == nil, len(events))
			return err
		})
		fmt.Printf("accepted %d\n", n)
		if n == 0 {
			t.Fatal("no complete copies")
		}
	}
	if role == "sender" {
		data := make([]byte, chunk+1)
		if _, err := rand.Read(data); err != nil {
			t.Fatal("random input")
		}
		publish(data)
		fmt.Println(key.Public().Hex())
		if !input.Scan() || input.Text() != "ready" {
			t.Fatal("missing receipt signal")
		}
		got := readEach(t, ctx, m, key, route.Remote)
		want := sha256.Sum256(data)
		if !bytes.Equal(got, want[:]) {
			t.Fatal("receipt mismatch")
		}
		fmt.Println("digest verified")
		return
	}
	data := readEach(t, ctx, m, key, route.Remote)
	if len(data) != chunk+1 {
		t.Fatal("packet length")
	}
	hash := sha256.Sum256(data)
	publish(hash[:])
	fmt.Println("ready")
}

func readEach(t *testing.T, ctx context.Context, m *Mailbox, key nostr.SecretKey, remote string) []byte {
	t.Helper()
	// Independent assemblies prove each operator returned the full packet.
	// The trace permits at most three connections within the read window.
	received := make(chan []byte, len(operators))
	for _, host := range operators {
		m.work.Go(func() {
			start := time.Now()
			run, cancel := context.WithTimeout(ctx, liveReadWindow)
			defer cancel()
			trace := &liveTrace{}
			l := &listener{dial: trace.dial, box: newAssembly(), frames: make(chan transport.Frame, 1)}
			done := make(chan struct{})
			go func() { defer close(done); l.listen(run, host, key, remote, m) }()
			var data []byte
			select {
			case f := <-l.frames:
				data = f.Body
			case <-run.Done():
			}
			cancel()
			<-done
			code := "verified"
			if data == nil {
				code = l.failed[host]
				if code == "" {
					code = "timeout"
				}
			}
			fmt.Printf("read %s result=%s attempts=%d connected=%d millis=%d %s sequence=%.64s\n", host, code, trace.attempts, trace.connected, time.Since(start).Milliseconds(), trace.summary(), trace.sequence)
			received <- data
		})
	}
	var raw []byte
	count := 0
	for range operators {
		data := <-received
		if data == nil {
			continue
		}
		if raw != nil && !bytes.Equal(raw, data) {
			t.Fatal("divergent operator copies")
		}
		raw = data
		count++
	}
	fmt.Printf("verified %d\n", count)
	if count != len(operators) {
		t.Error("incomplete history")
	}
	return raw
}

type liveTrace struct {
	readDiagnostics
	socket
	attempts, connected int
}

func (t *liveTrace) next(ctx context.Context) (frame, error) {
	if t.attempts < 3 {
		read, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		ctx = read
	}
	f, err := t.socket.next(ctx)
	if err == nil {
		t.observe(f)
	}
	return f, err
}

func (t *liveTrace) dial(ctx context.Context, host string, key nostr.SecretKey, run func(*wire) error) error {
	if t.attempts >= 3 {
		<-ctx.Done()
		return ctx.Err()
	}
	t.attempts++
	t.sequence += "D"
	return connect(ctx, host, key, func(w *wire) error {
		t.connected++
		if w.attempted {
			t.sequence += "P"
			t.auth++
		}
		t.socket = w.socket
		w.socket = t
		return run(w)
	})
}
