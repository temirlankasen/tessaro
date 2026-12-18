package nostrmail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"fiatjaf.com/nostr"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/transport"
)

type sendFunc func(context.Context, string, []nostr.Event) error

func replicate(ctx context.Context, r transport.Route, data []byte, send sendFunc) int {
	return replicateUntil(ctx, r, data, 0, send)
}
func replicateUntil(ctx context.Context, r transport.Route, data []byte, until int64, send sendFunc) int {
	from, err := nostr.SecretKeyFromHex(r.Secret)
	if err != nil {
		return 0
	}
	to, err := nostr.PubKeyFromHex(r.Remote)
	parts := split(data)
	if err != nil || len(parts) == 0 {
		return 0
	}
	hosts := selected(r.Operators)
	result := make(chan bool, len(hosts))
	for _, host := range hosts {
		go func() {
			events := make([]nostr.Event, len(parts))
			for i, p := range parts {
				e, wrapErr := wrapUntil(from, to, p, until)
				if wrapErr != nil {
					result <- false
					return
				}
				events[i] = e
			}
			result <- send(ctx, host, events) == nil
		}()
	}
	accepted := 0
	for range hosts {
		if <-result {
			accepted++
		}
	}
	return accepted
}

type publication struct {
	copies   int
	complete time.Time
}
type listener struct {
	count      int
	stop       context.CancelFunc
	dial       func(context.Context, string, nostr.SecretKey, func(*wire) error) error
	last       time.Time
	assemblyMu sync.Mutex
	box        assembly
	frames     chan transport.Frame
	statusMu   sync.Mutex
	failed     map[string]string
	verified   map[string]int
}
type job struct {
	route transport.Route
	hash  string
}

// Mailbox owns bounded background work so that a large, paced publication
// cannot hold the daemon operation lock or exceed one sync budget.
type Mailbox struct {
	ctx       context.Context
	cancel    context.CancelFunc
	wake      func()
	mu        sync.Mutex
	work      sync.WaitGroup
	sends     map[job]*publication
	listeners map[transport.Route]*listener
	next      map[string]time.Time
	confirmed map[job]*copies
	paused    map[string]time.Time
	auth      map[string]authPause
}

// New starts no network activity until a local route is explicitly used.
func New(wake func()) *Mailbox {
	ctx, cancel := context.WithCancel(context.Background())
	return &Mailbox{ctx: ctx, cancel: cancel, wake: wake, sends: make(map[job]*publication), listeners: make(map[transport.Route]*listener), next: make(map[string]time.Time), confirmed: make(map[job]*copies), paused: make(map[string]time.Time)}
}

// Close cancels active sockets and waits for their owners.
func (m *Mailbox) Close() {
	m.mu.Lock()
	m.cancel()
	m.mu.Unlock()
	m.work.Wait()
}

func (m *Mailbox) pace(ctx context.Context, host string) error {
	m.mu.Lock()
	next := m.next[host]
	if next.Before(time.Now()) {
		next = time.Now()
	}
	m.next[host] = next.Add(2 * time.Second)
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(next)):
		if m.backoff(host, time.Now()) > 0 {
			return errRate
		}
		return nil
	}
}

func (m *Mailbox) send(key nostr.SecretKey) sendFunc {
	return func(ctx context.Context, host string, events []nostr.Event) error {
		return connect(ctx, host, key, func(w *wire) error {
			for _, e := range events {
				if err := m.pace(ctx, host); err != nil {
					return err
				}
				if err := w.publish(ctx, e); err != nil {
					return err
				}
			}
			return nil
		})
	}
}

// Publish returns the last completed attempt when available. A zero count
// without error means the asynchronous operation has not finished yet.
func (m *Mailbox) Publish(ctx context.Context, r transport.Route, data []byte) (int, error) {
	return m.publish(ctx, r, data, false, 0)
}

// PublishControl reserves a pair of workers for receipts under data load.
func (m *Mailbox) PublishControl(ctx context.Context, r transport.Route, data []byte) (int, error) {
	return m.publish(ctx, r, data, true, 0)
}

// PublishSignal uses data capacity and signs a NIP-40 expiry on every wrap.
func (m *Mailbox) PublishSignal(ctx context.Context, r transport.Route, data []byte, until int64) (int, error) {
	if until <= time.Now().Unix() {
		return 0, errInvalid
	}
	return m.publish(ctx, r, data, false, until)
}
func (m *Mailbox) publish(ctx context.Context, r transport.Route, data []byte, control bool, until int64) (int, error) {
	if len(selected(r.Operators)) == 0 {
		return 0, errInvalid
	}
	if len(data) == 0 || len(data) > protocol.MaxPacket || Public(r.Secret) == "" || !Valid(r.Remote) {
		return 0, errInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.ctx.Err() != nil {
		return 0, errOffline
	}
	k := job{r, digest(data)}
	if pending := m.sends[k]; pending != nil {
		if pending.complete.IsZero() {
			return 0, nil
		}
		delete(m.sends, k)
		pending.copies = min(pending.copies, m.remaining(k, time.Now()))
		if pending.copies == 0 {
			return 0, errOffline
		}
		return pending.copies, nil
	}
	active, large := 0, 0
	for j, s := range m.sends {
		if s.complete.IsZero() {
			active++
			if s.copies < 0 {
				large++
			}
		} else if time.Since(s.complete) > 2*time.Minute {
			delete(m.sends, j)
		}
	}
	if active >= 12 || !control && active >= 10 || len(data) > chunk && (large >= 3 || !control && large >= 2) {
		return 0, transport.ErrBusy
	}
	p := new(publication)
	if len(data) > chunk {
		p.copies = -1
	}
	m.sends[k] = p
	body := slices.Clone(data)
	key, err := nostr.SecretKeyFromHex(r.Secret)
	if err != nil {
		return 0, errInvalid
	}
	m.work.Go(func() {
		end := time.Now().Add(5 * time.Minute)
		if until > 0 {
			end = time.Unix(until, 0)
		}
		run, cancel := context.WithDeadline(m.ctx, end)
		defer cancel()
		count := m.fillUntil(run, r, body, time.Now(), until, m.send(key))
		m.mu.Lock()
		p.copies, p.complete = count, time.Now()
		m.mu.Unlock()
		m.wake()
	})
	return 0, nil
}

// Read drains authenticated frames and refreshes subscriptions for this route.
func (m *Mailbox) Read(ctx context.Context, r transport.Route) ([]transport.Frame, error) {
	hosts := selected(r.Operators)
	if len(hosts) == 0 {
		return nil, errInvalid
	}
	key, err := nostr.SecretKeyFromHex(r.Secret)
	if err != nil || key == (nostr.SecretKey{}) || r.Remote != "" && !Valid(r.Remote) {
		return nil, errInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.ctx.Err() != nil {
		return nil, errOffline
	}
	l := m.listeners[r]
	if l == nil {
		for old, listener := range m.listeners {
			if old.Secret == r.Secret && old.Remote == r.Remote && listener.stop != nil {
				listener.stop()
				delete(m.listeners, old)
			}
		}
		if len(m.listeners) >= 64 {
			return nil, errOffline
		}
		run, cancel := context.WithCancel(m.ctx)
		l = &listener{stop: cancel, count: len(hosts), box: newAssembly(), frames: make(chan transport.Frame, 64)}
		m.listeners[r] = l
		m.work.Go(func() {
			tick := time.NewTicker(time.Minute)
			defer tick.Stop()
			for {
				select {
				case <-run.Done():
					return
				case <-tick.C:
					m.mu.Lock()
					if m.listeners[r] == l && time.Since(l.last) > time.Minute {
						delete(m.listeners, r)
						cancel()
					}
					m.mu.Unlock()
				}
			}
		})
		for _, host := range hosts {
			m.work.Go(func() { l.listen(run, host, key, r.Remote, m) })
		}
	}
	l.last = time.Now()
	var result []transport.Frame
	for range len(l.frames) {
		result = append(result, <-l.frames)
	}
	return result, l.outage()
}

func (l *listener) listen(ctx context.Context, host string, key nostr.SecretKey, peer string, m *Mailbox) {
	dial := l.dial
	if dial == nil {
		dial = connect
	}
	var cursor historyCursor
	failures := 0
	for ctx.Err() == nil {
		for wait := m.backoff(host, time.Now()); wait > 0; wait = m.backoff(host, time.Now()) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		run, cancel := context.WithCancel(ctx)
		err := dial(run, host, key, func(w *wire) error {
			// Reaching WSS ends the network outage even if history is slow.
			// Operator authentication and rate-limit cooldowns are separate.
			failures = 0
			window, used := time.Now(), 0
			accept := func(e nostr.Event) {
				if cursor.known(e.ID, time.Now()) {
					return
				}
				if time.Since(window) >= time.Second {
					window, used = time.Now(), 0
				}
				if used >= 64 {
					select {
					case <-run.Done():
						return
					case <-time.After(time.Until(window.Add(time.Second))):
					}
					window, used = time.Now(), 0
				}
				used++
				p, author, openErr := open(e, key, peer)
				if openErr != nil {
					return
				}
				cursor.remember(e.ID, time.Now())
				l.statusMu.Lock()
				if l.verified == nil {
					l.verified = make(map[string]int)
				}
				l.verified[host]++
				l.statusMu.Unlock()
				l.assemblyMu.Lock()
				data := l.box.add(author, p, time.Now())
				l.assemblyMu.Unlock()
				if data != nil {
					select {
					case l.frames <- transport.Frame{Author: author, Body: data}:
						m.wake()
					case <-run.Done():
					}
				}
			}
			// Subscribe first. Recover truncated history through overlapping time
			// windows. Only completed scans advance this operator's cursor.
			since := cursor.since(time.Now())
			b := fmt.Appendf(nil, `["REQ","live",{"kinds":[1059],"#p":["%s"],"since":%d,"limit":1}]`, key.Public().Hex(), since)
			setup, stop := context.WithTimeout(run, 30*time.Second)
			defer stop()
			if reqErr := w.request(setup, b, "live", accept); reqErr != nil {
				return reqErr
			}
			l.health(host, nil)
			until := time.Now().Unix()
			page := 0
			if historyErr := w.history(run, since, until, accept, &page); historyErr != nil {
				return historyErr
			}
			cursor.through = until
			m.readable(host)
			// During history, the reader may be waiting on local custody and
			// cannot process pong frames. Bound socket reads individually.
			if live, ok := w.socket.(conn); ok {
				pingCtx, cancelPing := context.WithCancel(run)
				defer cancelPing()
				go keepAlive(pingCtx, live.Conn)
			}
			for {
				f, readErr := w.next(run)
				if readErr != nil {
					return readErr
				}
				if f.limited() {
					return errRate
				}
				if f.str(0) != "EVENT" || f.str(1) != "live" || len(f) != 3 {
					return errOffline
				}
				var e nostr.Event
				if e.UnmarshalJSON(f[2]) == nil {
					accept(e)
				}
			}
		})
		if err != nil && run.Err() == nil {
			if errors.Is(err, errAuthRejected) {
				m.rejectAuth(host, time.Now())
			}
			if errors.Is(err, errRate) {
				m.pause(host, time.Now())
			}
			l.health(host, err)
		}
		cancel()
		delay := 5 * time.Second << failures
		failures = 1
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
