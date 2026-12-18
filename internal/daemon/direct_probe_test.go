package daemon

import "testing"

func directLiveEnabled(ci, mode string) bool { return ci == "" && mode == "webrtc" }

func TestDirectProbeRequiresExplicitGate(t *testing.T) {
	if directLiveEnabled("yes", "webrtc") || directLiveEnabled("", "") || directLiveEnabled("", "synthetic") || !directLiveEnabled("", "webrtc") {
		t.Fatal("incorrect live gate")
	}
}
