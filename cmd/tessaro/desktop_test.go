package main

import (
	"strings"
	"testing"
)

func TestDesktopExplicitManualProfile(t *testing.T) {
	t.Setenv("CODEX_THREAD_ID", "foreign")
	init, err := parseCommand([]string{"init", "--desktop", "--file-permissions"})
	if err != nil {
		t.Fatal(err)
	}
	o := initializationOptions(init, "/fixture")
	if !o.Desktop || o.SessionLabel != "claude-desktop" || o.CodexThreadID != "" || o.Orca != nil {
		t.Fatal("desktop did not select an isolated mailbox")
	}
	for _, args := range [][]string{{"mcp", "--desktop"}, {"mcp", "--desktop", "--current"}, {"mcp", "--desktop", "--orca-bot", "other"}, {"mcp", "--desktop", "--session", "other"}} {
		c, parseErr := parseCommand(args)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		m, optionErr := mcpOptions(t.Context(), c)
		if len(args) == 2 {
			if optionErr != nil || !m.Manual || m.Session != "claude-desktop" || m.CodexThread != "" {
				t.Fatal("invalid desktop binding")
			}
		} else if optionErr == nil {
			t.Fatal("ambiguous desktop selector")
		}
	}
	c, err := parseCommand([]string{"invite", "create", "--session", "claude-desktop", "--scope", "inform"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.request(strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
}
