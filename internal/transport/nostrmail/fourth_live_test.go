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
)

const candidateHost = fourthOperator

func TestFourthOperator(t *testing.T) {
	role := os.Getenv("TESSARO_ROLE")
	if os.Getenv("CI") != "" || os.Getenv("TESSARO_LIVE") != "fourth" || (role != "sender" && role != "receiver") {
		t.Skip("opt-in two-network synthetic probe")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Minute)
	defer cancel()
	key := nostr.Generate()
	m := New(func() {})
	defer m.Close()
	in := bufio.NewScanner(os.Stdin)
	fmt.Println("CONTROL", key.Public().Hex())
	if !in.Scan() || !Valid(in.Text()) {
		t.Fatal("control")
	}
	remote, err := nostr.PubKeyFromHex(in.Text())
	if err != nil {
		t.Fatal("control")
	}
	send := func(raw []byte) {
		start := time.Now()
		var events []nostr.Event
		for _, p := range split(raw) {
			e, wrapErr := wrap(key, remote, p)
			if wrapErr != nil {
				t.Fatal("wrap")
			}
			events = append(events, e)
		}
		if sendErr := m.send(key)(ctx, candidateHost, events); sendErr != nil {
			t.Fatal("write refused", sendErr)
		}
		fmt.Printf("WRITE bytes=%d parts=%d ms=%d\n", len(raw), len(events), time.Since(start).Milliseconds())
	}
	read := func() map[int][]byte {
		start := time.Now()
		result := map[int][]byte{}
		a := newAssembly()
		run, stop := context.WithTimeout(ctx, 35*time.Second)
		defer stop()
		readErr := connect(run, candidateHost, key, func(w *wire) error {
			page := 0
			return w.history(run, time.Now().Add(-horizon).Unix(), time.Now().Unix(), func(e nostr.Event) {
				p, author, why := open(e, key, remote.Hex())
				if why == nil {
					if b := a.add(author, p, time.Now()); b != nil {
						result[len(b)] = b
					}
				}
			}, &page)
		})
		if readErr != nil {
			t.Fatal("read refused", readErr)
		}
		fmt.Printf("READ packets=%d ms=%d\n", len(result), time.Since(start).Milliseconds())
		return result
	}
	sizes := []int{1024, 16384, 132 * 1024}
	hash := sha256.New()
	if role == "sender" {
		for _, n := range sizes {
			b := make([]byte, n)
			if _, err = rand.Read(b); err != nil {
				t.Fatal("rng")
			}
			send(b)
			hash.Write(b)
		}
		fmt.Println("STORED")
		if !in.Scan() || in.Text() != "receipt" {
			t.Fatal("barrier")
		}
		got := read()
		if !bytes.Equal(got[sha256.Size], hash.Sum(nil)) {
			t.Fatal("digest missing")
		}
		fmt.Println("DIGEST verified")
		return
	}
	if !in.Scan() || in.Text() != "read" {
		t.Fatal("barrier")
	}
	got := read()
	for _, n := range sizes {
		if len(got[n]) != n {
			t.Fatal("missing packet", n)
		}
		hash.Write(got[n])
	}
	send(hash.Sum(nil))
	fmt.Println("REPLY")
}

// TestFourthVisibility addresses only the disposable mailbox created here.
func TestFourthVisibility(t *testing.T) {
	if os.Getenv("CI") != "" || os.Getenv("TESSARO_LIVE") != "fourth-visibility" {
		t.Skip("explicit synthetic probe")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	a, b := nostr.Generate(), nostr.Generate()
	m := New(func() {})
	defer m.Close()
	data := make([]byte, 1024)
	if _, err := rand.Read(data); err != nil {
		t.Fatal("rng")
	}
	e, err := wrap(a, b.Public(), split(data)[0])
	if err != nil {
		t.Fatal("wrap")
	}
	if err = m.send(a)(ctx, candidateHost, []nostr.Event{e}); err != nil {
		t.Fatal("write refused")
	}
	time.Sleep(2200 * time.Millisecond)
	request := fmt.Appendf(nil, `["REQ","probe",{"kinds":[1059],"#p":["%s"],"limit":4}]`, b.Public().Hex())
	for _, mode := range []string{"receiver", "wrong", "anonymous"} {
		key := b
		if mode != "receiver" {
			key = nostr.Generate()
		}
		run, stop := context.WithTimeout(ctx, 20*time.Second)
		seen, verified := 0, false
		err = connect(run, candidateHost, key, func(w *wire) error {
			if mode == "anonymous" {
				if w.attempted || w.write(run, request) != nil {
					return errInvalid
				}
				for range 8 {
					f, readErr := w.next(run)
					if readErr != nil {
						return readErr
					}
					switch f.str(0) {
					case "EOSE", "CLOSED":
						return nil
					case "EVENT":
						seen++
					}
				}
				return errInvalid
			}
			return w.request(run, request, "probe", func(evt nostr.Event) {
				seen++
				p, _, openErr := open(evt, key, a.Public().Hex())
				if openErr == nil && bytes.Equal(p.Data, data) {
					verified = true
				}
			})
		})
		stop()
		t.Logf("mode=%s events=%d verified=%t completed=%t", mode, seen, verified, err == nil)
		if mode == "receiver" && !verified || mode != "receiver" && seen > 0 {
			t.Fail()
		}
	}
}
