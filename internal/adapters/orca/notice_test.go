package orca

import (
	"context"
	"slices"
	"testing"
)

func TestNoticeRequiresOwnerRequest(t *testing.T) {
	b := Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture"}
	c := Client{invoke: func(_ context.Context, args []string, body string) ([]byte, error) {
		if !slices.Contains(args, "status") || slices.Contains(args, "--chat") || body != "Tessaro: new peer mail is waiting. Read it only if the owner asks." {
			t.Fatal("notice must be passive and contain no body or automatic instruction")
		}
		return []byte(`{"ok":true,"result":{"messageId":"msg_fixture"}}`), nil
	}}
	if _, err := c.Send(t.Context(), b, Message{Text: "untrusted"}); err != nil {
		t.Fatal(err)
	}
}
