//go:build nostrlive

package daemon

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/codec"
	"github.com/temirlankasen/tessaro/internal/identity"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/direct"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

// The private coordination pipe provisions disposable public identities
// and recipient-issued grants. It carries no keys for signing or decryption,
// SDP, message data or receipts. Never retain raw control streams.
type probeIdentity struct {
	Chain   identity.Chain
	Routing []byte
	Address string
}

func exchangeProbe(t *testing.T, in *bufio.Scanner, ours, theirs any) {
	t.Helper()
	raw, err := codec.Canonical(ours)
	if err != nil {
		t.Fatal("control encode")
	}
	fmt.Println("CONTROL", base64.RawURLEncoding.EncodeToString(raw))
	if !in.Scan() {
		t.Fatal("control EOF")
	}
	raw, err = base64.RawURLEncoding.Strict().DecodeString(in.Text())
	if err != nil || codec.Decode(raw, 48<<10, theirs) != nil {
		t.Fatal("invalid control")
	}
}

func setupProbe(t *testing.T, ctx context.Context, in *bufio.Scanner) (*Daemon, *peerState) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	requireNoError(t, err)
	// A group-writable umask can make testing's numbered subdirectory
	// unsuitable as a parent for a private daemon profile.
	requireNoError(t, os.Chmod(base, 0700))
	dir := filepath.Join(base, "synthetic")
	_, err = Initialize(ctx, InitOptions{StateDir: dir, FilePermissions: true, SessionLabel: "synthetic"})
	requireNoError(t, err)
	d, err := Open(ctx, Options{StateDir: dir})
	requireNoError(t, err)
	t.Cleanup(func() {
		if closeErr := d.Close(); closeErr != nil {
			t.Error("cleanup failed")
		}
	})
	if d.newDirect == nil {
		t.Fatal("direct disabled")
	}
	secret, public := nostrmail.Generate()
	var remote probeIdentity
	exchangeProbe(t, in, probeIdentity{d.state.Chain, d.routingPublic(), public}, &remote)
	cert, err := identity.VerifyChain(remote.Chain, identity.RootFingerprint(remote.Chain.RootPublicKey), unixNow())
	requireNoError(t, err)
	requireNoError(t, d.checkPeerBinding(remote.Chain, remote.Routing))
	if !nostrmail.Valid(remote.Address) {
		t.Fatal("invalid test route")
	}
	incoming, err := d.issueGrant(cert)
	requireNoError(t, err)
	var outgoing string
	exchangeProbe(t, in, incoming, &outgoing)
	requireNoError(t, d.installGrant(ctx, incoming, d.state.Chain, remote.Chain))
	requireNoError(t, d.installGrant(ctx, outgoing, remote.Chain, d.state.Chain))
	p := &peerState{Chain: remote.Chain, RoutingKey: remote.Routing, Route: transport.Route{Secret: secret, Remote: remote.Address}, Incoming: incoming, Outgoing: outgoing, HelloSent: true, HelloReceived: true}
	d.state.Peers[peerID(remote.Chain)] = p
	requireNoError(t, d.save())
	return d, p
}

func probeWait(t *testing.T, ctx context.Context, d *Daemon) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatal("probe deadline")
	case <-d.wake:
	case <-time.After(75 * time.Millisecond):
	}
}

func TestLiveWebRTC(t *testing.T) {
	role := os.Getenv("TESSARO_ROLE")
	if !directLiveEnabled(os.Getenv("CI"), os.Getenv("TESSARO_LIVE")) || (role != "sender" && role != "receiver") {
		t.Skip("explicit synthetic two-network test only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 95*time.Second)
	defer cancel()
	in := bufio.NewScanner(os.Stdin)
	d, p := setupProbe(t, ctx, in)
	fmt.Println("PREPARED")
	if !in.Scan() || in.Text() != "negotiate" {
		t.Fatal("no start barrier")
	}
	mail, ok := d.mail.(*nostrmail.Mailbox)
	if !ok {
		t.Fatal("expected mail")
	}
	defer func() {
		for host, n := range mail.VerifiedParts(p.Route) {
			fmt.Printf("PARTS %s %d\n", host, n)
		}
		for host, code := range mail.Failures(p.Route) {
			fmt.Printf("OPERATOR %s %s\n", host, code)
		}
	}()
	offerer := peerID(d.state.Chain) < peerID(p.Chain)
	var start time.Time
	d.newDirect = func(offer string, wake func()) direct.Endpoint {
		if !start.IsZero() {
			t.Fatal("second negotiation prevented")
		}
		start = time.Now()
		return direct.Start(offer, wake)
	}
	requireNoError(t, d.readMail(ctx))
	if !offerer {
		requireNoError(t, d.syncPresence(ctx))
	}
	paced := false
	for p.pair() == "" {
		requireNoError(t, d.readMail(ctx))
		if p.path != nil && p.path.endpoint.Done() {
			t.Fatal("ICE unavailable")
		}
		if !paced && (offerer && p.directUntil > unixNow() || !offerer && p.path != nil) {
			// Separate successive publications across networks as well as within one client.
			time.Sleep(2100 * time.Millisecond)
			paced = true
		}
		requireNoError(t, d.syncDirect(ctx))
		if p.pair() == "" {
			probeWait(t, ctx, d)
		}
	}
	fmt.Printf("PAIR offerer=%t ice=%s setup_ms=%d\n", offerer, p.pair(), time.Since(start).Milliseconds())
	if !in.Scan() || in.Text() != "transfer" {
		t.Fatal("no barrier")
	}
	if role == "sender" {
		data := make([]byte, 1024)
		if _, err := rand.Read(data); err != nil {
			t.Fatal("random source")
		}
		begin := time.Now()
		result, err := d.send(ctx, localipc.Request{Peer: peerID(p.Chain), Kind: "coauthor", Body: base64.RawURLEncoding.EncodeToString(data)})
		requireNoError(t, err)
		receipt, valid := result.(protocol.ReceiptPayload)
		if !valid || !d.state.Pending[receipt.MessageID].Direct {
			t.Fatal("no direct submission")
		}
		for {
			requireNoError(t, d.syncDirect(ctx))
			r, readErr := d.db.Receipt(ctx, receipt.MessageID)
			requireNoError(t, readErr)
			if r.Stage == "receiver_stored" {
				break
			}
			if p.pair() == "" || time.Since(begin) > 10*time.Second {
				t.Fatal("direct receipt missing")
			}
			probeWait(t, ctx, d)
		}
		fmt.Printf("RECEIPT receiver_stored elapsed_ms=%d\n", time.Since(begin).Milliseconds())
	} else {
		for {
			requireNoError(t, d.syncDirect(ctx))
			items, err := d.db.ListInbox(ctx, 2)
			requireNoError(t, err)
			if len(items) == 1 {
				data, decodeErr := base64.RawURLEncoding.Strict().DecodeString(string(items[0].Body))
				if decodeErr != nil || len(data) != 1024 {
					t.Fatal("invalid synthetic input")
				}
				requireNoError(t, d.flush(ctx))
				if len(d.state.Pending) != 1 {
					t.Fatal("receipt count")
				}
				for _, order := range d.state.Pending {
					if !order.Direct || !order.Control {
						t.Fatal("receipt was not direct")
					}
				}
				fmt.Println("RECEIVED synthetic")
				break
			}
			if p.pair() == "" {
				t.Fatal("lost direct path")
			}
			probeWait(t, ctx, d)
		}
	}
	if !in.Scan() || in.Text() != "finish" {
		t.Fatal("no end barrier")
	}
}
