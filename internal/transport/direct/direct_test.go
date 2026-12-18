package direct

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/protocol"
)

func TestCandidatePolicy(t *testing.T) {
	private, shared := net.IPv4(10, 0, 0, 2), net.IPv4(100, 64, 0, 1)
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", private.String(), "169.254.169.254", net.IPv4(172, 16, 0, 1).String(), net.IPv4(192, 168, 0, 1).String(), shared.String(), "192.0.2.2", "198.18.1.1", "224.0.0.1", "::1", "fd00::1", "2001:db8::1"} {
		if publicIP(net.ParseIP(ip)) {
			t.Fatalf("unsafe candidate %s", ip)
		}
	}
	if !publicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("public IP blocked")
	}
	candidate := "a=candidate:1 1 udp 12 8.8.8.8 48211 typ srflx"
	s := candidate + " raddr " + private.String() + " rport 3333\r\na=candidate:2 1 udp 1 " + shared.String() + " 443 typ host\r\n"
	clean, n := filter(s, publicIP)
	if n != 1 || clean != candidate+"\r\n" {
		t.Fatal("unexpected private or related address")
	}
	for _, addr := range []string{"localhost", "peer.local", "127.0.0.1", "::ffff:8.8.8.8", "169.254.169.254", private.String()} {
		if _, n = filter(strings.ReplaceAll(candidate, "8.8.8.8", addr)+"\r\n", publicIP); n != 0 {
			t.Fatal("unsafe candidate passed")
		}
	}
}

func TestDirectLoopbackAndMaxPacket(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	config := settings{allow: func(ip net.IP) bool { return ip.IsLoopback() }, loopback: true}
	a := start("", notify, config)
	defer a.Close()
	wait := func(e Endpoint, condition func() bool) {
		t.Helper()
		for !condition() {
			if e.Done() {
				t.Fatal("endpoint closed before condition")
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-wake:
			}
		}
	}
	wait(a, func() bool { return a.Local() != "" })
	offer := a.Local()
	if Valid(offer) || !valid(offer, config.allow) {
		t.Fatal("loopback leaked into public policy")
	}
	if valid(offer+"a=candidate:3 1 udp 1 "+net.IPv4(10, 1, 1, 1).String()+" 80 typ host\r\n", config.allow) {
		t.Fatal("injected candidate")
	}
	b := start(offer, notify, config)
	defer b.Close()
	wait(b, func() bool { return b.Local() != "" })
	if !a.Answer(b.Local()) || a.Answer(b.Local()) {
		t.Fatal("answer replay")
	}
	wait(a, func() bool { return a.Pair() != "" && b.Pair() != "" })
	if !strings.Contains(a.Pair(), "udp") || strings.Contains(a.Pair(), "127.") {
		t.Fatal("missing or sensitive ICE evidence")
	}
	raw := bytes.Repeat([]byte{7}, protocol.MaxPacket)
	if !a.Send(raw) || a.Send(append(raw, 1)) {
		t.Fatal("packet bounds")
	}
	var got [][]byte
	wait(b, func() bool { got = b.Read(); return len(got) > 0 })
	if len(got) != 1 || !bytes.Equal(got[0], raw) {
		t.Fatal("packet changed")
	}
	b.Close()
	wait(a, func() bool { return a.Done() })
	if a.Send(raw) {
		t.Fatal("send after loss")
	}
}
func TestDirectChunkCorruption(t *testing.T) {
	parts := split(bytes.Repeat([]byte{1}, 30000))
	var a assembly
	if len(parts) < 2 || a.push(parts[1]) != nil {
		t.Fatal("orphan fragment")
	}
	parts[0][len(parts[0])-1] ^= 1
	for _, p := range parts {
		if a.push(p) != nil {
			t.Fatal("bad digest")
		}
	}
}

func TestDirectUnavailableWithoutEligibleRoute(t *testing.T) {
	e := start("", func() {}, settings{allow: func(net.IP) bool { return false }, loopback: true})
	defer e.Close()
	deadline := time.After(5 * time.Second)
	for !e.Done() {
		select {
		case <-deadline:
			t.Fatal("unbounded gathering")
		case <-time.After(time.Millisecond):
		}
	}
	if e.Pair() != "" || e.Local() != "" {
		t.Fatal("offered an unusable route")
	}
}
