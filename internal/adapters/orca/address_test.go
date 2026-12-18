package orca

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const shell = `{"ok":true,"result":{"terminal":{"handle":"term_fixture","connected":true,"writable":true,"orphaned":false,"executionHostId":"local","worktreeId":"w","tabId":"tab","leafId":"leaf","agentWait":null}}}`
const clearPane = `{"ok":true,"result":{"truncated":false,"agents":[{"paneKey":"tab:elsewhere","kind":"chat"}]}}`

func TestOnlyDedicatedTerminalCanOwnBotReplies(t *testing.T) {
	b := Binding{Bot: "bot_fixture", Run: "run_fixture", From: "term_fixture"}
	for _, tc := range []struct {
		name, term, agents string
		ok                 bool
	}{
		{"shell", shell, clearPane, true},
		{"agent", shell, strings.Replace(clearPane, "tab:elsewhere", "tab:leaf", 1), false},
		{"pending agent", strings.Replace(shell, "null", "{}", 1), clearPane, false},
		{"unknown", strings.Replace(shell, `,"agentWait":null`, "", 1), clearPane, false},
		{"stale", strings.Replace(shell, `"connected":true`, `"connected":false`, 1), clearPane, false},
		{"wrong handle", strings.Replace(shell, b.From, "term_other", 1), clearPane, false},
		{"truncated", shell, strings.Replace(clearPane, "false", "true", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Client{invoke: func(_ context.Context, args []string, _ string) ([]byte, error) {
				switch args[0] {
				case "terminal":
					if args[1] != "show" || !slices.Contains(args, b.From) {
						t.Fatal("wrong terminal selector")
					}
					return []byte(tc.term), nil
				case "agent":
					if !slices.Contains(args, "id:w") {
						t.Fatal("unscoped inspection")
					}
					return []byte(tc.agents), nil
				}
				return []byte(`{"ok":true,"result":{"runId":"run_fixture"}}`), nil
			}}
			if (c.Check(t.Context(), b) == nil) != tc.ok {
				t.Fatal("wrong address admission")
			}
		})
	}
	b.From = "orca_session_id:bot_chat"
	if b.Valid() {
		t.Fatal("chat accepted as return address")
	}
}
