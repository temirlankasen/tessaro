package nostrmail

import (
	"time"

	"github.com/temirlankasen/tessaro/internal/transport"
)

type authPause struct {
	until    time.Time
	failures int
}

// An AUTH refusal poisons write-only acknowledgments for this operator.
// After cooling down a subscription may probe it again, but writes cannot
// restore eligibility. Only a successful protected read clears the fence.
func (m *Mailbox) rejectAuth(host string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.auth == nil {
		m.auth = map[string]authPause{}
	}
	p := m.auth[host]
	if p.until.After(now) {
		return
	}
	p.until = now.Add(min(6*time.Hour, time.Minute<<min(p.failures, 9)))
	p.failures = min(10, p.failures+1)
	m.auth[host] = p
	for _, c := range m.confirmed {
		delete(c.until, host)
	}
}
func (m *Mailbox) readable(host string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.auth, host)
}
func (m *Mailbox) remaining(k job, now time.Time) int {
	count := 0
	if c := m.confirmed[k]; c != nil {
		for host, until := range c.until {
			if until.After(now) && m.auth[host].failures == 0 {
				count++
			}
		}
	}
	return count
}

// ConfirmedCopies excludes any operator that subsequently rejected AUTH.
func (m *Mailbox) ConfirmedCopies(route transport.Route, hash string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.remaining(job{route, hash}, time.Now())
}
