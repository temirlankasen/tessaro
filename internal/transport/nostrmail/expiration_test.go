package nostrmail

import (
	"fiatjaf.com/nostr"
	"strconv"
	"testing"
	"time"
)

func TestSignalOuterExpiration(t *testing.T) {
	a, b := nostr.Generate(), nostr.Generate()
	until := time.Now().Unix() + 120
	p := split([]byte("synthetic"))[0]
	e, err := wrapUntil(a, b.Public(), p, until)
	if err != nil || len(e.Tags) != 2 || e.Tags[1][0] != "expiration" || e.Tags[1][1] != strconv.FormatInt(until, 10) {
		t.Fatal("expiration missing", err)
	}
	if _, _, err = open(e, b, a.Public().Hex()); err != nil {
		t.Fatal(err)
	}
	e.Tags[1][1] = "1"
	if _, _, err = open(e, b, a.Public().Hex()); err == nil {
		t.Fatal("modified expiration")
	}
	stale, err := wrapUntil(a, b.Public(), p, time.Now().Unix()-1)
	if err == nil {
		if _, _, err = open(stale, b, a.Public().Hex()); err == nil {
			t.Fatal("expired signal")
		}
	}
}
