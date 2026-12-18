package mcp

import (
	"bytes"
	"strings"
	"testing"
)

func TestManualDiscoveryBeforeMailboxStarts(t *testing.T) {
	caller := &recordingCaller{}
	opts := Options{Session: "claude-desktop", Manual: true, Caller: caller}
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"desktop","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n"
	var out bytes.Buffer
	if err := Serve(t.Context(), strings.NewReader(input), &out, opts); err != nil {
		t.Fatal(err)
	}
	if len(caller.requests) != 0 || !strings.Contains(out.String(), "peer_inbox") || strings.Contains(out.String(), "peer_join") {
		t.Fatal("discovery requested authority or advertised join")
	}
	input += `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"peer_list","arguments":{}}}` + "\n"
	if err := Serve(t.Context(), strings.NewReader(input), &out, opts); err != nil {
		t.Fatal(err)
	}
	if len(caller.requests) != 3 || caller.requests[0].Method != "hello" || caller.requests[0].Session != opts.Session || caller.requests[1].Method != "peers" || caller.requests[1].Capability == "" || caller.requests[2].Method != "bye" {
		t.Fatal("manual tool bypassed the mailbox binding")
	}
}
