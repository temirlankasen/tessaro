package mcp

import (
	"encoding/json"
	"testing"
)

func TestJoinMailOnly(t *testing.T) {
	r, err := toolRequest("peer_join", json.RawMessage(`{"mail_only":true}`))
	if err != nil || !r.MailOnly {
		t.Fatal("owner cannot decline WebRTC", err)
	}
	for _, raw := range []string{`{"mail_only":null}`, `{"mail_only":"true"}`} {
		if _, err = toolRequest("peer_join", json.RawMessage(raw)); err == nil {
			t.Fatal("ambiguous opt-out")
		}
	}
}
