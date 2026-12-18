package transport_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/invite"
	"github.com/temirlankasen/tessaro/internal/transport"
)

// Import the production packages without the ordered relay regression helpers.
func TestMailboxBuildRejectsLegacyProfileAndLink(t *testing.T) {
	if transport.OrderedFixture {
		t.Fatal("ordered fixture active in a product import")
	}
	link := "https://relay.example/i/" + strings.Repeat("A", 22) + "#v=1&ik=" + strings.Repeat("A", 43) + "&ek=" + strings.Repeat("B", 42) + "A&fp=" + strings.Repeat("a", 64) + "&mh=" + strings.Repeat("b", 64)
	if _, err := invite.ParseLink(link); err == nil {
		t.Fatal("accepted v1")
	}
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := daemon.Initialize(t.Context(), daemon.InitOptions{StateDir: dir, SessionLabel: "explicit", FilePermissions: true, RelayURL: "https://relay.example"}); err == nil {
		t.Fatal("accepted custom server")
	}
}
