package main

import (
	"strings"
	"testing"
)

func TestOrcaProfileRequiresExplicitDedicatedAddress(t *testing.T) {
	t.Setenv("ORCA_TERMINAL_HANDLE", "term_live")
	c, err := parseCommand([]string{"init", "--orca-bot", "bot_test", "--orca-run", "run_dedicated", "--file-permissions"})
	if err != nil {
		t.Fatal(err)
	}
	opts := initializationOptions(c, "/fixture")
	if opts.Orca == nil || opts.Orca.From != "term_live" || opts.Orca.Coauthor || opts.SessionLabel != "orca-bot_test" {
		t.Fatal("unsafe profile")
	}
	c, err = parseCommand([]string{"invite", "create", "--session", "orca-bot_test", "--scope", "inform"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.request(strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
}

func TestOrcaMCPRequiresPinnedBot(t *testing.T) {
	c, err := parseCommand([]string{"mcp", "--orca-bot", "bot_fixture"})
	if err != nil {
		t.Fatal(err)
	}
	options, err := mcpOptions(t.Context(), c)
	if err != nil || options.Session != "orca-bot_fixture" || !options.Manual {
		t.Fatal("missing explicit binding", err)
	}
}

func TestOrcaRebindRequiresTerminalEnvironment(t *testing.T) {
	c, err := parseCommand([]string{"orca", "rebind", "--session", "orca-bot_test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCA_TERMINAL_HANDLE", "term_new")
	r, err := c.request(strings.NewReader(""))
	if err != nil || r.Method != "orca.rebind" || r.Body != "term_new" {
		t.Fatal(err)
	}
	t.Setenv("ORCA_TERMINAL_HANDLE", "orca_session_id:chat")
	if _, err = c.request(strings.NewReader("")); err == nil {
		t.Fatal("chat rebind")
	}
}
