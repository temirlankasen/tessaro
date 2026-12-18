package nostrmail

import (
	"testing"
	"time"
)

func liveEnabled(ci, flag, role string) bool {
	return ci == "" && flag == "synthetic" && (role == "sender" || role == "receiver")
}

func TestLiveGateRejectsImplicitOrCI(t *testing.T) {
	for _, c := range []struct {
		ci, flag, role string
		allowed        bool
	}{
		{"true", "synthetic", "sender", false}, {"", "synthetic", "", false}, {"", "", "receiver", false}, {"", "synthetic", "receiver", true}, {"", "synthetic", "sender", true},
	} {
		if liveEnabled(c.ci, c.flag, c.role) != c.allowed {
			t.Fatal("unexpected live admission")
		}
	}
}

func TestLiveReadDiagnostics(t *testing.T) {
	if liveReadWindow != 60*time.Second {
		t.Fatal("wrong read window")
	}
	trace := &readDiagnostics{}
	trace.observe(response("AUTH", "secret"))
	trace.observe(response("CLOSED", "live", "auth-required: hidden"))
	trace.observe(response("EOSE", "live"))
	trace.observe(response("EVENT", "h1", "hidden"))
	got := trace.summary()
	if got != "auth=1 closed=1 eose=1 events=1 notice=0 limited=0 ok_true=0 ok_false=0 reason=none" {
		t.Fatal("unsafe or incomplete diagnostics", got)
	}
}
