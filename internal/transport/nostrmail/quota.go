package nostrmail

import (
	"context"
	"errors"
	"strings"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/transport"
)

var errRate = errors.New("operator rate limit")

const copyLifetime = 6 * time.Hour

type copies struct {
	until   map[string]time.Time
	touched time.Time
}

func (f frame) limited() bool {
	var reason string
	switch f.str(0) {
	case "OK":
		reason = f.str(3)
	case "NOTICE":
		reason = f.str(1)
	case "CLOSED":
		reason = f.str(2)
	}
	reason = strings.ToLower(reason)
	return strings.Contains(reason, "rate-limit") || strings.Contains(reason, "rate limit") || strings.Contains(reason, "too many")
}

func (m *Mailbox) backoff(host string, now time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return max(m.paused[host].Sub(now), m.auth[host].until.Sub(now))
}
func (m *Mailbox) pause(host string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.paused[host] = now.Add(time.Minute)
}

// fill counts previously acknowledged full copies but only transmits to
// missing operators. Cache entries are bounded, short lived transport hints.
func (m *Mailbox) fill(ctx context.Context, r transport.Route, body []byte, now time.Time, send sendFunc) int {
	return m.fillUntil(ctx, r, body, now, 0, send)
}
func (m *Mailbox) fillUntil(ctx context.Context, r transport.Route, body []byte, now time.Time, until int64, send sendFunc) int {
	k := job{r, digest(body)}
	m.mu.Lock()
	known := m.confirmed[k]
	if known == nil {
		if len(m.confirmed) >= 4096 {
			var oldest job
			var at time.Time
			for id, item := range m.confirmed {
				if at.IsZero() || item.touched.Before(at) {
					oldest, at = id, item.touched
				}
			}
			delete(m.confirmed, oldest)
		}
		known = &copies{until: make(map[string]time.Time)}
		m.confirmed[k] = known
	}
	known.touched = now
	m.mu.Unlock()
	replicateUntil(ctx, r, body, until, func(run context.Context, host string, events []nostr.Event) error {
		m.mu.Lock()
		denied := m.auth[host].failures != 0
		fresh := known.until[host].After(now)
		m.mu.Unlock()
		if denied {
			return errAuthRejected
		}
		if fresh {
			return nil
		}
		if m.backoff(host, now) > 0 {
			return errRate
		}
		err := send(run, host, events)
		if errors.Is(err, errAuthRejected) {
			m.rejectAuth(host, now)
		}
		if errors.Is(err, errRate) {
			m.pause(host, now)
		}
		if err == nil {
			m.mu.Lock()
			if m.auth[host].failures == 0 {
				known.until[host] = now.Add(copyLifetime)
			}
			m.mu.Unlock()
		}
		return err
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.remaining(k, now)
}

// Requested invalidates stale acceptance evidence after a signed gap request
// or a duplicate. A replay cannot force more than one refresh per minute.
func (m *Mailbox) Requested(r transport.Route, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := job{r, digest(body)}
	if c := m.confirmed[k]; c != nil && time.Since(c.touched) >= time.Minute {
		delete(m.confirmed, k)
		if p := m.sends[k]; p != nil && !p.complete.IsZero() {
			delete(m.sends, k)
		}
	}
}
