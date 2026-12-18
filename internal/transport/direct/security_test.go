package direct

import (
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/pion/webrtc/v4"
)

func isolatedPeers(t *testing.T, answerIP string, filter func(net.IP) bool) (*webrtc.PeerConnection, *webrtc.PeerConnection) {
	t.Helper()
	router, err := vnet.NewRouter(&vnet.RouterConfig{CIDR: "0.0.0.0/0", LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := router.Stop(); stopErr != nil {
			t.Error(stopErr)
		}
	})
	node := func(ip string, allow func(net.IP) bool) *webrtc.PeerConnection {
		network, netErr := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{ip}})
		if netErr != nil {
			t.Fatal(netErr)
		}
		if netErr = router.AddNet(network); netErr != nil {
			t.Fatal(netErr)
		}
		pc, pcErr := (settings{network: network, allow: allow}).connect()
		if pcErr != nil {
			t.Fatal(pcErr)
		}
		t.Cleanup(func() {
			if closeErr := pc.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		})
		return pc
	}
	a, b := node("1.2.3.4", filter), node(answerIP, publicIP)
	if err = router.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.CreateDataChannel(label, nil); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func exchange(t *testing.T, a, b *webrtc.PeerConnection, alter func(string) string) {
	t.Helper()
	gather := func(pc *webrtc.PeerConnection, d webrtc.SessionDescription) string {
		ready := webrtc.GatheringCompletePromise(pc)
		if err := pc.SetLocalDescription(d); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("ICE gathering timeout")
		}
		return pc.LocalDescription().SDP
	}
	offer, err := a.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: gather(a, offer)}); err != nil {
		t.Fatal(err)
	}
	answer, err := b.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := alter(gather(b, answer))
	if err = a.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: raw}); err != nil {
		t.Fatal(err)
	}
}

func TestDTLSFingerprintMismatch(t *testing.T) {
	a, b := isolatedPeers(t, "1.2.3.5", publicIP)
	states := make(chan webrtc.DTLSTransportState, 8)
	a.SCTP().Transport().OnStateChange(func(s webrtc.DTLSTransportState) { states <- s })
	exchange(t, a, b, func(s string) string {
		const prefix = "a=fingerprint:sha-256 "
		before, after, ok := strings.Cut(s, prefix)
		if !ok || len(after) < 2 {
			t.Fatal("no DTLS pin")
		}
		wrong := "00"
		if after[:2] == wrong {
			wrong = "FF"
		}
		return before + prefix + wrong + after[2:]
	})
	deadline := time.After(8 * time.Second)
	started := false
	for {
		select {
		case <-deadline:
			t.Fatal("no DTLS outcome", a.SCTP().Transport().State())
		case s := <-states:
			switch s {
			case webrtc.DTLSTransportStateConnecting:
				started = true
			case webrtc.DTLSTransportStateConnected:
				t.Fatal("wrong fingerprint connected")
			case webrtc.DTLSTransportStateFailed, webrtc.DTLSTransportStateClosed:
				if !started {
					t.Fatal("DTLS did not start")
				}
				return
			case webrtc.DTLSTransportStateNew, webrtc.DTLSTransportStateUnknown:
				continue
			}
		}
	}
}

func TestPeerReflexivePrivateFilter(t *testing.T) {
	for _, deny := range []bool{false, true} {
		t.Run(map[bool]string{false: "positive_control", true: "deny_private"}[deny], func(t *testing.T) {
			private := net.IPv4(10, 5, 4, 3)
			var observed atomic.Bool
			a, b := isolatedPeers(t, private.String(), func(ip net.IP) bool {
				if ip.Equal(private) {
					observed.Store(true)
					if !deny {
						return true
					}
				}
				return publicIP(ip)
			})
			selected := make(chan *webrtc.ICECandidatePair, 1)
			a.SCTP().Transport().ICETransport().OnSelectedCandidatePairChange(func(pair *webrtc.ICECandidatePair) {
				select {
				case selected <- pair:
				default:
				}
			})
			// The offered address of B never names its real private source. The
			// authenticated STUN check from that source must hit Pion’s prflx filter.
			exchange(t, a, b, func(raw string) string {
				if !strings.Contains(raw, private.String()) {
					t.Fatal("missing virtual candidate")
				}
				return strings.ReplaceAll(raw, private.String(), "1.2.3.9")
			})
			select {
			case pair := <-selected:
				if deny || pair.Remote.Typ != webrtc.ICECandidateTypePrflx || pair.Remote.Address != private.String() {
					t.Fatal("unexpected ICE path")
				}
			case <-time.After(4 * time.Second):
				if !deny || !observed.Load() {
					t.Fatal("private peer-reflexive check was not exercised")
				}
			}
		})
	}
}
