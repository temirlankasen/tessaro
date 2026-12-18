package nostrmail

import (
	"fmt"
	"strings"
	"time"
)

const liveReadWindow = 60 * time.Second

// Only locally defined labels may reach the diagnostic channel. In
// particular, do not echo server-supplied reasons, keys or challenges.
type readDiagnostics struct {
	auth, closed, eose, events, notice, limited int
	sequence                                    string
	ok, denied                                  int
	reason                                      string
}

func (t *readDiagnostics) observe(f frame) {
	switch f.str(0) {
	case "AUTH":
		t.auth++
		t.sequence += "A"
	case "CLOSED":
		t.closed++
		t.sequence += "C"
	case "EOSE":
		t.eose++
		t.sequence += "E"
	case "EVENT":
		t.events++
		t.sequence += "M"
	case "NOTICE":
		t.notice++
		t.sequence += "N"
	case "OK":
		if len(f) > 2 && string(f[2]) == "true" {
			t.ok++
			t.sequence += "Y"
		} else if len(f) > 2 && string(f[2]) == "false" {
			t.denied++
			reason := strings.ToLower(f.str(3))
			switch {
			case strings.Contains(reason, "serviceurl"):
				t.reason = "service_url_missing"
			case strings.Contains(reason, "relay tag"):
				t.reason = "relay_tag_mismatch"
			case strings.Contains(reason, "challenge"):
				t.reason = "challenge_mismatch"
			default:
				t.reason = "other"
			}
			t.sequence += "X"
		}
	default:
		t.sequence += "U"
	}
	if f.limited() {
		t.limited++
	}
}
func (t *readDiagnostics) summary() string {
	reason := t.reason
	if reason == "" {
		reason = "none"
	}
	return fmt.Sprintf("auth=%d closed=%d eose=%d events=%d notice=%d limited=%d ok_true=%d ok_false=%d reason=%s", t.auth, t.closed, t.eose, t.events, t.notice, t.limited, t.ok, t.denied, reason)
}
