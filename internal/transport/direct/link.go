package direct

import (
	"context"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

const label = "tessaro-v1"

// Endpoint is one negotiation attempt. Its caller validates signed signaling
// before supplying an offer or answer. Send only means local enqueue.
type Endpoint interface {
	Local() string
	Answer(string) bool
	Pair() string
	Send([]byte) bool
	Read() [][]byte
	Done() bool
	Close()
}

type settings struct {
	allow    func(net.IP) bool
	loopback bool
	network  transport.Net
}
type link struct {
	ctx             context.Context
	cancel          context.CancelFunc
	closed          chan struct{}
	wake            func()
	conf            settings
	initiator       bool
	answered, bound atomic.Bool
	answers         chan string
	opened          chan *webrtc.DataChannel
	tx, rx          chan []byte
	mu              sync.Mutex
	local, pair     string
}

// Start gathers an offer when offer is empty, otherwise answers a verified
// offer. Network operations never hold the daemon's journal lock.
func Start(offer string, wake func()) Endpoint { return start(offer, wake, settings{allow: publicIP}) }

// StartOnNetwork uses an isolated network stack without an external STUN
// server. The candidate and remote address checks are identical to Start.
func StartOnNetwork(offer string, wake func(), network transport.Net) Endpoint {
	return start(offer, wake, settings{allow: publicIP, network: network})
}
func start(offer string, wake func(), conf settings) *link {
	ctx, cancel := context.WithCancel(context.Background())
	l := &link{ctx: ctx, cancel: cancel, closed: make(chan struct{}), wake: wake, conf: conf, initiator: offer == "",
		answers: make(chan string, 1), opened: make(chan *webrtc.DataChannel, 1), tx: make(chan []byte, 8), rx: make(chan []byte, 16)}
	go l.run(offer)
	return l
}

func (l *link) Local() string { l.mu.Lock(); defer l.mu.Unlock(); return l.local }
func (l *link) Pair() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Done() {
		return ""
	}
	return l.pair
}
func (l *link) Done() bool { return l.ctx.Err() != nil }
func (l *link) Close()     { l.cancel(); <-l.closed }
func (l *link) Answer(sdp string) bool {
	if !l.initiator || l.Done() || l.Local() == "" || !valid(sdp, l.conf.allow) || !l.answered.CompareAndSwap(false, true) {
		return false
	}
	l.answers <- sdp
	return true
}
func (l *link) Send(b []byte) bool {
	if len(b) == 0 || len(b) > protocol.MaxPacket || l.Pair() == "" {
		return false
	}
	select {
	case l.tx <- slices.Clone(b):
		return true
	default:
		return false
	}
}
func (l *link) Read() [][]byte {
	var result [][]byte
	for range len(l.rx) {
		result = append(result, <-l.rx)
	}
	return result
}

func (c settings) connect() (*webrtc.PeerConnection, error) {
	var se webrtc.SettingEngine
	logger := logging.NewDefaultLoggerFactory()
	logger.Writer = io.Discard
	se.LoggerFactory = logger
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetRemoteIPFilter(c.allow)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetSTUNGatherTimeout(6 * time.Second)
	se.SetICETimeouts(5*time.Second, 10*time.Second, 2*time.Second)
	var cfg webrtc.Configuration
	switch {
	case c.network != nil:
		se.SetNet(c.network)
	case c.loopback:
		se.SetIncludeLoopbackCandidate(true)
		se.SetIPFilter(c.allow)
	default:
		se.SetInterfaceFilter(func(name string) bool {
			return strings.HasPrefix(name, "en") || strings.HasPrefix(name, "eth") || strings.HasPrefix(name, "wl")
		})
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{"stun:stun.cloudflare.com:3478"}}}
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
}

func (l *link) bind(dc *webrtc.DataChannel) {
	if dc.Label() != label || !dc.Ordered() || dc.MaxPacketLifeTime() != nil || dc.MaxRetransmits() != nil || !l.bound.CompareAndSwap(false, true) {
		l.cancel()
		return
	}
	dc.OnOpen(func() {
		select {
		case l.opened <- dc:
		default:
			l.cancel()
		}
	})
	dc.OnError(func(error) { l.cancel() })
	dc.OnClose(l.cancel)
	var a assembly
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if msg.IsString || l.Done() {
			return
		}
		if body := a.push(msg.Data); body != nil {
			select {
			case l.rx <- body:
				l.wake()
			default:
				l.cancel()
			}
		}
	})
}

func (l *link) run(offer string) {
	defer func() { l.cancel(); close(l.closed); l.wake() }()
	if !l.initiator && !valid(offer, l.conf.allow) {
		return
	}
	pc, err := l.conf.connect()
	if err != nil {
		return
	}
	defer func() {
		if closeErr := pc.Close(); closeErr != nil {
			l.cancel()
		}
	}()
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateDisconnected || s == webrtc.PeerConnectionStateClosed {
			l.cancel()
		}
	})
	pc.OnDataChannel(l.bind)
	deadline, stop := context.WithTimeout(l.ctx, 60*time.Second)
	defer stop()
	var local webrtc.SessionDescription
	if l.initiator {
		dc, createErr := pc.CreateDataChannel(label, nil)
		if createErr != nil {
			return
		}
		l.bind(dc)
		local, err = pc.CreateOffer(nil)
	} else {
		if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}) != nil {
			return
		}
		local, err = pc.CreateAnswer(nil)
	}
	if err != nil {
		return
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if pc.SetLocalDescription(local) != nil {
		return
	}
	select {
	case <-deadline.Done():
		return
	case <-gathered:
	}
	description := pc.LocalDescription()
	if description == nil {
		return
	}
	clean, _ := filter(description.SDP, l.conf.allow)
	if !valid(clean, l.conf.allow) {
		return
	}
	l.mu.Lock()
	l.local = clean
	l.mu.Unlock()
	l.wake()
	if l.initiator {
		select {
		case <-deadline.Done():
			return
		case answer := <-l.answers:
			if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}) != nil {
				return
			}
		}
	}
	select {
	case <-deadline.Done():
		return
	case dc := <-l.opened:
		stop()
		l.serve(pc, dc)
	}
}

func (l *link) serve(pc *webrtc.PeerConnection, dc *webrtc.DataChannel) {
	pair, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Local == nil || pair.Remote == nil || !l.conf.allow(net.ParseIP(pair.Remote.Address)) {
		return
	}
	l.mu.Lock()
	l.pair = pair.Local.Typ.String() + "/" + pair.Local.Protocol.String() + "->" + pair.Remote.Typ.String() + "/" + pair.Remote.Protocol.String()
	l.mu.Unlock()
	l.wake()
	for {
		select {
		case <-l.ctx.Done():
			return
		case b := <-l.tx:
			for _, part := range split(b) {
				if dc.BufferedAmount() > 2<<20 || dc.Send(part) != nil {
					return
				}
			}
		}
	}
}
