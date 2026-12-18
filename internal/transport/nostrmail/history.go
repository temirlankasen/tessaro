package nostrmail

import (
	"errors"
	"maps"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

// One cursor belongs to one route/operator read loop. A cold process starts
// with the full horizon: buffered frames may not have reached durable custody.
type historyCursor struct {
	through int64
	seen    map[nostr.ID]time.Time
	fifo    []nostr.ID
	head    int
}

func (c *historyCursor) since(now time.Time) int64 {
	start := now.Add(-horizon).Unix()
	if c.through <= 0 || c.through > now.Unix() {
		return start
	}
	return max(start, c.through-int64((48*time.Hour+5*time.Minute)/time.Second))
}
func (c *historyCursor) known(id nostr.ID, now time.Time) bool { return now.Before(c.seen[id]) }
func (c *historyCursor) remember(id nostr.ID, now time.Time) {
	if c.seen == nil {
		c.seen = map[nostr.ID]time.Time{}
	}
	if _, ok := c.seen[id]; !ok {
		if len(c.fifo) < 16384 {
			c.fifo = append(c.fifo, id)
		} else {
			delete(c.seen, c.fifo[c.head])
			c.fifo[c.head] = id
			c.head = (c.head + 1) % len(c.fifo)
		}
	}
	c.seen[id] = now.Add(horizon)
}

func (l *listener) health(host string, err error) {
	l.statusMu.Lock()
	defer l.statusMu.Unlock()
	if l.failed == nil {
		l.failed = map[string]string{}
	}
	switch {
	case err == nil:
		delete(l.failed, host)
	case errors.Is(err, errPolicy):
		l.failed[host] = "policy_unavailable"
	case errors.Is(err, errAuthRejected):
		l.failed[host] = "auth_rejected"
	case errors.Is(err, errRate):
		l.failed[host] = "rate_limited"
	default:
		l.failed[host] = "offline"
	}
}

func (l *listener) outage() error {
	l.statusMu.Lock()
	defer l.statusMu.Unlock()
	n := l.count
	if n == 0 {
		n = len(operators)
	}
	if len(l.failed) == n {
		return errOffline
	}
	return nil
}

// Failures exposes only static operator names and sanitized reasons.
func (m *Mailbox) Failures(r transport.Route) map[string]string {
	m.mu.Lock()
	l := m.listeners[r]
	m.mu.Unlock()
	if l == nil {
		return nil
	}
	l.statusMu.Lock()
	defer l.statusMu.Unlock()
	return maps.Clone(l.failed)
}

// VerifiedParts reports authenticated event counts, not complete writes.
func (m *Mailbox) VerifiedParts(r transport.Route) map[string]int {
	m.mu.Lock()
	l := m.listeners[r]
	m.mu.Unlock()
	if l == nil {
		return nil
	}
	l.statusMu.Lock()
	defer l.statusMu.Unlock()
	return maps.Clone(l.verified)
}
