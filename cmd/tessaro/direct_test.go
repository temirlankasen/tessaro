package main

import (
	"strings"
	"testing"
)

func TestDirectSelectionCLI(t *testing.T) {
	for _, verb := range []string{"on", "off"} {
		c, err := parseCommand([]string{"direct", verb, "--session", "s", "--peer", "p"})
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.request(strings.NewReader(""))
		if err != nil || r.Method != "direct."+verb || r.Peer != "p" {
			t.Fatal(r, err)
		}
	}
	for _, args := range [][]string{{"invite", "create", "--current", "--session", "s", "--scope", "coauthor", "--mail-only"}, {"join", "--session", "s", "--scope", "coauthor", "--link-stdin", "--mail-only"}} {
		c, err := parseCommand(args)
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.request(strings.NewReader("synthetic"))
		if err != nil || !r.MailOnly {
			t.Fatal("ignored --mail-only", err)
		}
	}
	for _, args := range [][]string{nil, {"--mail-only"}, {"--no-invite"}} {
		f := newConnectFake(t).withProfile()
		got := f.run(args...)
		if got.code != 0 || !strings.Contains(got.stdout, "--mail-only") || !strings.Contains(got.stdout, "IP") {
			t.Fatal("missing privacy choice", got.code)
		}
	}
}
