package mcp

import (
	"encoding/json"
	"testing"
)

func TestMCPInformSendAndNoJoinOnManualHost(t *testing.T) {
	r, err := toolRequest("peer_send", json.RawMessage(`{"kind":"inform","body":"literal","peer":"p"}`))
	if err != nil || r.Kind != "inform" {
		t.Fatal(err)
	}
	if _, err = toolRequest("peer_send", json.RawMessage(`{"kind":"ask","body":"literal","peer":"p"}`)); err == nil {
		t.Fatal("ask enabled")
	}
	initialized := true
	b := &sessionBinding{options: Options{Manual: true}}
	got := dispatch(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"peer_join","arguments":{}}}`), b, &initialized)
	if got.Error == nil {
		t.Fatal("manual host accepted join")
	}
}
