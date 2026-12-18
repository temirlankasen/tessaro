package orca

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestPersistentRunAndBoundReply(t *testing.T) {
	b := Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture", Coauthor: true}
	var called int
	c := Client{invoke: func(_ context.Context, args []string, body string) ([]byte, error) {
		called++
		switch args[1] {
		case "show":
			return []byte(shell), nil
		case "list":
			return []byte(clearPane), nil
		case "run-current":
			return []byte(`{"ok":true,"result":{"runId":"run_fixture"}}`), nil
		case "send":
			if strings.Contains(strings.Join(args, " "), "marker") || !strings.Contains(body, "marker") || !slices.Contains(args, b.Run) || !slices.Contains(args, b.From) {
				t.Fatal("unsafe send")
			}
			return []byte(`{"ok":true,"result":{"messageId":"msg_test","chatId":"chat_test"}}`), nil
		case "inbox":
			if !slices.Contains(args, "run:run_fixture") {
				t.Fatal("unscoped read")
			}
			return []byte(`{"ok":true,"result":{"messages":[{"from_handle":"bot:other","body":"wrong","payload":{"requestId":"msg_test"}},{"from_handle":"bot:bot_fixture","body":"right","payload":{"requestId":"msg_test"}}]}}`), nil
		}
		return nil, ErrUnavailable
	}}
	if err := c.Check(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	a, err := c.Send(t.Context(), b, Message{Wake: true, Text: "marker"})
	if err != nil || a.ID != "msg_test" {
		t.Fatal(err)
	}
	replies, err := c.Replies(t.Context(), b, a.ID)
	if err != nil || len(replies) != 1 || replies[0] != "right" {
		t.Fatal(err)
	}
	b.Run = "run_other"
	if c.Check(t.Context(), b) == nil {
		t.Fatal("run substitution")
	}
	b.From = "invented"
	if b.Valid() {
		t.Fatal("invented mailbox")
	}
}

func TestReplyInOriginalTerminalRequiresSameRun(t *testing.T) {
	b := Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture", Coauthor: true}
	for _, same := range []bool{true, false} {
		reads := 0
		c := Client{invoke: func(_ context.Context, args []string, _ string) ([]byte, error) {
			switch {
			case args[1] == "show":
				return []byte(shell), nil
			case args[1] == "list":
				return []byte(clearPane), nil
			case args[1] == "inbox" && slices.Contains(args, "run:"+b.Run):
				return []byte(`{"ok":true,"result":{"messages":[]}}`), nil
			case args[1] == "run-current" && slices.Contains(args, b.From):
				if !same {
					return []byte(`{"ok":true,"result":{"runId":"run_other"}}`), nil
				}
				return []byte(`{"ok":true,"result":{"runId":"run_fixture"}}`), nil
			case args[1] == "inbox" && slices.Contains(args, b.From):
				reads++
				return []byte(`{"ok":true,"result":{"messages":[{"from_handle":"bot:bot_fixture","body":"right","payload":{"requestId":"msg_test"}}]}}`), nil
			}
			t.Fatal("unexpected selector")
			return nil, ErrUnavailable
		}}
		replies, err := c.Replies(t.Context(), b, "msg_test")
		if same && (err != nil || reads != 1 || !slices.Equal(replies, []string{"right"})) {
			t.Fatal("lost direct terminal reply")
		}
		if !same && (reads != 0 || len(replies) != 0) {
			t.Fatal("crossed Run boundary")
		}
	}
}

func TestSendDistinguishesRefusalFromLostResponse(t *testing.T) {
	b := Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture", Coauthor: true}
	for _, tc := range []struct {
		out    string
		denied bool
	}{
		{`{"ok":false,"error":{"code":"chat_not_found"}}`, true},
		{`{"ok":false,"error":{"code":"timeout"}}`, false},
		{`{"ok":false}`, false}, {"", false}, {`{"ok":true,"result":{}}`, false},
	} {
		c := Client{invoke: func(context.Context, []string, string) ([]byte, error) { return []byte(tc.out), ErrUnavailable }}
		if _, err := c.Send(t.Context(), b, Message{Wake: true, Text: "literal"}); err == nil || errors.Is(err, ErrRejected) != tc.denied {
			t.Fatal(tc, err)
		}
	}
	if _, err := (Client{}).Send(t.Context(), b, Message{Wake: true, Text: strings.Repeat("x", 1<<18)}); !errors.Is(err, ErrRejected) {
		t.Fatal("local refusal", err)
	}
}
