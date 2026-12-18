package orca

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func TestRunReplyFromVerifiedBotChat(t *testing.T) {
	b := Binding{Bot: "bot_uuid", Run: "run_fixture", From: "term_fixture", Coauthor: true}
	rows := []map[string]string{}
	for _, tc := range []struct{ from, name, request, body string }{
		{"orca_session_id:home", "Test Bot", "msg_target", "unrelated home"},
		{"orca_session_id:other", "Test Bot", "msg_target", "foreign session"},
		{"orca_session_id:question", "Wrong Bot", "msg_target", "foreign bot"},
		{"orca_session_id:question", "Test Bot", "msg_other", "wrong correlation"},
		{"orca_session_id:question", "Test Bot", "msg_target", "verified reply"},
	} {
		nested, err := json.Marshal(map[string]any{"requestId": tc.request, "botAnswer": map[string]string{"from": tc.name}})
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, map[string]string{"type": "status", "from_handle": tc.from, "body": tc.body, "payload": string(nested)})
	}
	rows = append(rows, map[string]string{"payload": "broken"})
	c := Client{invoke: func(_ context.Context, args []string, _ string) ([]byte, error) {
		if args[1] == "inbox" && slices.Contains(args, "run:run_fixture") {
			return json.Marshal(map[string]any{"ok": true, "result": map[string]any{"messages": rows}})
		}
		if args[0] == "bot" && args[1] == "chats" && slices.Contains(args, b.Bot) && slices.Contains(args, "--all") {
			return []byte(`{"ok":true,"result":{"bot":"Test Bot","chats":[{"id":"home","home":true},{"id":"question","home":false}]}}`), nil
		}
		t.Fatal("unscoped query")
		return nil, ErrUnavailable
	}}
	got, err := c.Replies(t.Context(), b, "msg_target")
	if err != nil || !slices.Equal(got, []string{"verified reply"}) {
		t.Fatal("lost or misattributed bot reply", err, len(got))
	}
}
