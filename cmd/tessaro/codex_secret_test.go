package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

func TestCodexInvitationNeverContinuesToProvider(t *testing.T) {
	raw := "https://tessaro.invalid/i/AAAAAAAAAAAAAAAAAAAAAA#v=2&ik=secret-marker&ek=secret&ops=123"
	calls := serveHook(t, func(localipc.Request) (any, error) { return hookOffer(), nil })
	for _, prompt := range []string{raw, strings.ToUpper(raw), raw[8:], strings.Replace(raw, "tessaro", "tes\n saro", 1), "/join " + raw, strings.Repeat("long ", 16000) + raw} {
		for _, unbound := range []bool{false, true} {
			input := hookInput()
			input["prompt"] = prompt
			if unbound {
				input["unknown"] = true
			}
			var out strings.Builder
			executeHook(t, input, &out)
			checkCodexBlock(t, out.String())
		}
	}
	if len(calls()) != 0 {
		t.Fatal("blocked prompt acknowledged an offer or recorded an invitation")
	}
}

func TestCodexInvitationStillBlockedAfterCancellation(t *testing.T) {
	input := hookInput()
	input["prompt"] = "https://tessaro.invalid/i/route#v=2&ik=secret"
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out strings.Builder
	if runCodexHookContext(ctx, strings.NewReader(string(raw)), &out) != 0 {
		t.Fatal("hook failure")
	}
	checkCodexBlock(t, out.String())
}

func checkCodexBlock(t *testing.T, raw string) {
	t.Helper()
	var output struct{ Decision, Reason string }
	if json.Unmarshal([]byte(raw), &output) != nil || output.Decision != "block" || !strings.Contains(output.Reason, "--link-stdin") || strings.Contains(strings.ToLower(raw), "secret") || strings.Contains(raw, "tessaro.invalid") {
		t.Fatal("invitation was exposed or not blocked")
	}
}

func TestCodexMCPDoesNotInvitePasting(t *testing.T) {
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "")
	t.Setenv("CLAUDE_CODE_MESSAGING_TOKEN", "")
	for _, thread := range []string{"", hookThread} {
		t.Setenv("CODEX_THREAD_ID", thread)
		c, err := parseCommand([]string{"mcp", "--current"})
		if err != nil {
			t.Fatal(err)
		}
		options, err := mcpOptions(t.Context(), c)
		if err != nil || !options.Manual {
			t.Fatal("Codex MCP advised an owner paste", err)
		}
	}
}
