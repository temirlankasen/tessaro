// Package fake provides a deterministic, manually scheduled transport.
package fake

import (
	"context"
	"github.com/temirlankasen/tessaro/internal/transport"
	"slices"
)

// Delivery can be dropped or reordered by a test before Read.
type Delivery struct {
	To string
	transport.Frame
}

// Mail simulates independently controlled publication and delivery.
type Mail struct {
	Sent    []Delivery
	Copies  int
	Failure error
	Public  func(string) string
}

func (m *Mail) key(secret string) string {
	if m.Public != nil {
		return m.Public(secret)
	}
	return secret
}

// Publish records the immutable bytes of an attempted send.
func (m *Mail) Publish(_ context.Context, r transport.Route, b []byte) (int, error) {
	if m.Failure == nil {
		m.Sent = append(m.Sent, Delivery{r.Remote, transport.Frame{Author: m.key(r.Secret), Body: slices.Clone(b)}})
	}
	return m.Copies, m.Failure
}

// Read drains only frames addressed to this pair.
func (m *Mail) Read(_ context.Context, r transport.Route) ([]transport.Frame, error) {
	var result []transport.Frame
	m.Sent = slices.DeleteFunc(m.Sent, func(d Delivery) bool {
		if d.To != m.key(r.Secret) || r.Remote != "" && d.Author != r.Remote {
			return false
		}
		result = append(result, d.Frame)
		return true
	})
	return result, nil
}
