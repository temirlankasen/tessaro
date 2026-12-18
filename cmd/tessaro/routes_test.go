package main

import (
	"strings"
	"testing"
)

func TestOperatorRoutesCLI(t *testing.T) {
	for _, args := range [][]string{
		{"routes", "set", "--peer", "p", "--session", "s", "--operators", "134"},
		{"routes", "export", "--peer", "p", "--session", "s"},
		{"routes", "import", "--peer", "p", "--session", "s", "--stdin"},
	} {
		c, err := parseCommand(args)
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.request(strings.NewReader("opaque\n"))
		if err != nil || r.Method != "routes."+args[1] || r.Peer != "p" {
			t.Fatal(r, err)
		}
	}
}
