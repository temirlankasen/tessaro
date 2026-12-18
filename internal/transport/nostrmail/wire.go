package nostrmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip42"
	"github.com/coder/websocket"
)

// Compiled into the signed release. Wire addresses never enter this list.
var operators = [...]string{"auth.nostr1.com", "relay.nostri.me", "relay.monostr.com"}
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var errOffline = errors.New("mailbox unavailable")
var errAuthRejected = errors.New("auth_rejected")
var errPolicy = errors.New("mailbox policy unavailable")

type limits struct {
	Frame   int  `json:"max_message_length"`
	Content int  `json:"max_content_length"`
	Limit   int  `json:"max_limit"`
	Paid    bool `json:"payment_required"`
	Pow     int  `json:"min_pow_difficulty"`
	Auth    bool `json:"auth_required"`
}

func policy(ctx context.Context, host string) (limits, error) {
	var doc struct {
		Lim limits `json:"limitation"`
	}
	if !allowedOperator(host) {
		return limits{}, errPolicy
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return limits{}, errPolicy
	}
	req.Header.Set("Accept", "application/nostr+json")
	res, err := client.Do(req)
	if err != nil {
		return limits{}, errOffline
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if closeErr := res.Body.Close(); err != nil || closeErr != nil || res.StatusCode >= 500 {
		return limits{}, errOffline
	}
	if res.StatusCode == http.StatusTooManyRequests {
		return limits{}, errRate
	}
	if res.StatusCode != 200 || len(data) > 65536 || json.Unmarshal(data, &doc) != nil || doc.Lim.Paid || doc.Lim.Pow > 0 {
		return limits{}, errPolicy
	}
	return doc.Lim, nil
}

type frame []json.RawMessage

func (f frame) str(i int) string {
	var s string
	if i < len(f) && json.Unmarshal(f[i], &s) == nil {
		return s
	}
	return ""
}

type socket interface {
	next(context.Context) (frame, error)
	write(context.Context, []byte) error
}
type conn struct{ *websocket.Conn }

func (c conn) next(ctx context.Context) (frame, error) {
	kind, b, err := c.Read(ctx)
	var f frame
	if err != nil || kind != websocket.MessageText || json.Unmarshal(b, &f) != nil || len(f) < 2 {
		return nil, errOffline
	}
	return f, nil
}
func (c conn) write(ctx context.Context, b []byte) error {
	return c.Write(ctx, websocket.MessageText, b)
}

type wire struct {
	socket
	host      string
	key       nostr.SecretKey
	attempted bool
	lim       limits
}

// A silent dead connection after a network change must not suppress history
// recovery for the full subscription lifetime. The reader handles pong frames.
func keepAlive(ctx context.Context, c *websocket.Conn) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			probe, cancel := context.WithTimeout(ctx, 4*time.Second)
			err := c.Ping(probe)
			cancel()
			if err != nil {
				if closeErr := c.CloseNow(); closeErr != nil {
					return
				}
				return
			}
		}
	}
}

func connect(ctx context.Context, host string, key nostr.SecretKey, run func(*wire) error) (result error) {
	setup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	lim, err := policy(setup, host)
	if err != nil {
		return err
	}
	return connectSocket(ctx, host, key, lim, run)
}

func connectSocket(ctx context.Context, host string, key nostr.SecretKey, lim limits, run func(*wire) error) (result error) {
	if !allowedOperator(host) {
		return errPolicy
	}
	setup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, res, err := websocket.Dial(setup, "wss://"+host+"/", &websocket.DialOptions{HTTPClient: client})
	if res != nil && res.Body != nil {
		if closeErr := res.Body.Close(); closeErr != nil {
			return errOffline
		}
	}
	if err != nil {
		return errOffline
	}
	defer func() {
		if closeErr := c.CloseNow(); closeErr != nil && result == nil {
			result = errOffline
		}
	}()
	c.SetReadLimit(65536)
	w := wire{socket: conn{c}, host: host, key: key, lim: lim}
	if lim.Auth || host == operators[0] {
		f, readErr := w.next(setup)
		if readErr != nil || f.str(0) != "AUTH" {
			return errOffline
		}
		if err = w.auth(setup, f.str(1), ""); err != nil {
			return err
		}
	}
	return run(&w)
}

func (w *wire) auth(ctx context.Context, ch, subscription string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if !allowedOperator(w.host) || w.attempted || len(ch) < 1 || len(ch) > 1024 {
		return errInvalid
	}
	w.attempted = true
	url := "wss://" + w.host
	if w.host == operators[0] {
		url += "/"
	}
	e := nip42.CreateUnsignedAuthEvent(ch, w.key.Public(), url)
	if e.Sign(w.key) != nil {
		return errInvalid
	}
	return w.event(ctx, "AUTH", e, subscription)
}

func (w *wire) event(ctx context.Context, op string, e nostr.Event, subscription string) error {
	b := []byte(`["` + op + `",` + e.String() + `]`)
	if w.lim.Frame > 0 && len(b) > w.lim.Frame || w.lim.Content > 0 && len(e.Content) > w.lim.Content {
		return errPolicy
	}
	if w.write(ctx, b) != nil {
		return errOffline
	}
	var challenge string
	for range 4 {
		f, err := w.next(ctx)
		if err != nil {
			return err
		}
		// An immediate challenge can cross our first REQ. Ignore the tail
		// of that subscription while awaiting the exact AUTH event ID.
		// request sends the original REQ again only after a positive OK.
		if op == "AUTH" && f.str(0) == "OK" && f.str(1) == e.ID.Hex() && len(f) >= 3 && string(f[2]) == "false" {
			return errAuthRejected
		}
		if f.limited() {
			return errRate
		}
		if op == "AUTH" && subscription != "" && f.str(1) == subscription && (f.str(0) == "EOSE" || f.str(0) == "EVENT" || f.str(0) == "CLOSED") {
			continue
		}
		if f.str(0) == "AUTH" && op == "EVENT" && !w.attempted {
			challenge = f.str(1)
			continue
		}
		if op == "EVENT" && f.str(0) == "OK" && f.str(1) == e.ID.Hex() && strings.HasPrefix(f.str(3), "auth-required") && !w.attempted {
			if err = w.auth(ctx, challenge, ""); err != nil {
				return err
			}
			if w.write(ctx, b) != nil {
				return errOffline
			}
			continue
		}
		if f.str(0) == "OK" && f.str(1) == e.ID.Hex() && len(f) >= 3 && string(f[2]) == "true" {
			return nil
		}
		return errOffline
	}
	return errOffline
}
func (w *wire) publish(ctx context.Context, e nostr.Event) error { return w.event(ctx, "EVENT", e, "") }

func (w *wire) request(ctx context.Context, b []byte, id string, accept func(nostr.Event)) error {
	if w.write(ctx, b) != nil {
		return errOffline
	}
	for range 520 {
		read, cancel := context.WithTimeout(ctx, 45*time.Second)
		f, err := w.next(read)
		cancel()
		if err != nil {
			return err
		}
		if f.limited() {
			return errRate
		}
		switch f.str(0) {
		case "CLOSED":
			if f.str(1) != id || w.attempted || !strings.HasPrefix(f.str(2), "auth-required") {
				return errOffline
			}
			readAuth, stop := context.WithTimeout(ctx, 45*time.Second)
			f, err = w.next(readAuth)
			stop()
			if err != nil || f.str(0) != "AUTH" {
				return errOffline
			}
			fallthrough
		case "AUTH":
			if err = w.auth(ctx, f.str(1), id); err != nil {
				return err
			}
			if w.write(ctx, b) != nil {
				return errOffline
			}
		case "EOSE":
			if f.str(1) == id {
				return nil
			}
		case "EVENT":
			var e nostr.Event
			if (f.str(1) == id || f.str(1) == "live") && len(f) == 3 && json.Unmarshal(f[2], &e) == nil {
				accept(e)
			}
		default:
			return errOffline
		}
	}
	return errOffline
}

func (w *wire) history(ctx context.Context, since, until int64, accept func(nostr.Event), page *int) error {
	*page++
	limit := 500
	if w.lim.Limit > 0 {
		limit = min(limit, w.lim.Limit)
	}
	id := fmt.Sprintf("h%d", *page)
	b := fmt.Appendf(nil, `["REQ","%s",{"kinds":[1059],"#p":["%s"],"since":%d,"until":%d,"limit":%d}]`, id, w.key.Public().Hex(), since, until, limit)
	n := 0
	// The idle timeout belongs to socket reads, never to the consumer.
	err := w.request(ctx, b, id, func(e nostr.Event) { n++; accept(e) })
	if err != nil {
		return err
	}
	if err := w.write(ctx, fmt.Appendf(nil, `["CLOSE","%s"]`, id)); err != nil {
		return err
	}
	if n >= limit && until-since > 1 {
		mid := since + (until-since)/2
		if err := w.history(ctx, mid, until, accept, page); err != nil {
			return err
		}
		return w.history(ctx, since, mid, accept, page)
	}
	return nil
}
