package daemon

import (
	"testing"
	"time"

	"github.com/temirlankasen/tessaro/internal/transport/direct"
)

func advertise(t *testing.T, from, to *Daemon) {
	t.Helper()
	delete(from.heartbeatSent, peerID(to.state.Chain))
	requireNoError(t, from.syncPresence(t.Context()))
	requireNoError(t, to.readMail(t.Context()))
}

func TestPaceDirectFailuresAndMailOnly(t *testing.T) {
	atClock(t, time.Now().Unix())
	for _, mailOnly := range []bool{false, true} {
		a, b, m, _, _ := directPeers(t)
		var x, y *directStub
		attempts := 0
		a.newDirect = func(string, func()) direct.Endpoint {
			attempts++
			x, y = new(directStub), new(directStub)
			x.other, y.other = y, x
			return x
		}
		b.newDirect = func(string, func()) direct.Endpoint { return y }
		if mailOnly {
			b.newDirect = nil
		}
		count := 0
		start := unixNow() + 1
		for sec := int64(0); sec < 3600; sec += 30 {
			clockFrozen.Store(start + sec)
			if x != nil {
				x.Close()
				y.Close()
			}
			if sec%600 == 0 {
				advertise(t, b, a)
			}
			requireNoError(t, a.syncDirect(t.Context()))
			count += len(m.Sent)
			if count > 10 || mailOnly && attempts != 0 {
				t.Fatalf("mail-only=%t attempts=%d signals=%d", mailOnly, attempts, count)
			}
			requireNoError(t, b.readMail(t.Context()))
			requireNoError(t, b.syncDirect(t.Context()))
			count += len(m.Sent)
			requireNoError(t, a.readMail(t.Context()))
		}
		if !mailOnly && (attempts < 2 || count > 10) {
			t.Fatal(attempts, count)
		}
		t.Logf("mail-only=%t attempts=%d signals=%d per hour", mailOnly, attempts, count)
	}
}
