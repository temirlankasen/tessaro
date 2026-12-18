// Package nostrmail implements the release-pinned Tessaro mailbox profile.
package nostrmail

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip44"
	"fiatjaf.com/nostr/nip59"
	"github.com/temirlankasen/tessaro/internal/protocol"
)

const chunk = 4096
const horizon = 9 * 24 * time.Hour

var errInvalid = errors.New("invalid mailbox packet")

// Generate returns an independent transport key for one direction of pairing.
func Generate() (secret, public string) {
	key := nostr.Generate()
	return key.Hex(), key.Public().Hex()
}

// Public returns the canonical mailbox address, or empty on invalid input.
func Public(secret string) string {
	k, err := nostr.SecretKeyFromHex(secret)
	if err != nil || k == (nostr.SecretKey{}) {
		return ""
	}
	return k.Public().Hex()
}

// Valid checks a canonical x-only public key on the curve.
func Valid(addr string) bool {
	k, err := nostr.PubKeyFromHex(addr)
	return err == nil && k.Hex() == addr
}

func digest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

type part struct {
	Hash         string
	Index, Count int
	Data         []byte
}

func split(raw []byte) []part {
	if len(raw) == 0 || len(raw) > protocol.MaxPacket {
		return nil
	}
	parts := make([]part, (len(raw)+chunk-1)/chunk)
	hash := digest(raw)
	for i := range parts {
		parts[i] = part{hash, i, len(parts), raw[i*chunk : min(len(raw), (i+1)*chunk)]}
	}
	return parts
}

func wrap(from nostr.SecretKey, to nostr.PubKey, p part) (nostr.Event, error) {
	return wrapUntil(from, to, p, 0)
}
func wrapUntil(from nostr.SecretKey, to nostr.PubKey, p part, until int64) (nostr.Event, error) {
	key, err := nip44.GenerateConversationKey(to, from)
	if err != nil {
		return nostr.Event{}, errInvalid
	}
	content, err := json.Marshal(p)
	if err != nil {
		return nostr.Event{}, err
	}
	rumor := nostr.Event{Kind: 14, CreatedAt: nostr.Now(), PubKey: from.Public(), Tags: nostr.Tags{{"p", to.Hex()}}, Content: string(content)}
	rumor.SetID()
	return nip59.GiftWrap(rumor, to, func(s string) (string, error) { return nip44.Encrypt(s, key) }, func(e *nostr.Event) error { return e.Sign(from) }, func(e *nostr.Event) {
		if until > 0 {
			e.Tags = append(e.Tags, nostr.Tag{"expiration", strconv.FormatInt(until, 10)})
		}
	})
}

func addressed(e nostr.Event, to nostr.PubKey) bool {
	return len(e.Tags) == 1 && len(e.Tags[0]) == 2 && e.Tags[0][0] == "p" && e.Tags[0][1] == to.Hex()
}

func decrypt(e nostr.Event, to nostr.SecretKey) (nostr.Event, error) {
	var inner nostr.Event
	key, err := nip44.GenerateConversationKey(e.PubKey, to)
	if err != nil {
		return inner, errInvalid
	}
	plain, err := nip44.Decrypt(e.Content, key)
	if err != nil || json.Unmarshal([]byte(plain), &inner) != nil || !inner.CheckID() {
		return inner, errInvalid
	}
	return inner, nil
}

func open(e nostr.Event, to nostr.SecretKey, expected string) (part, string, error) {
	var p part
	if e.Kind != 1059 || !e.CheckID() || !e.VerifySignature() {
		return p, "", errInvalid
	}
	if len(e.Tags) == 2 && len(e.Tags[1]) == 2 && e.Tags[1][0] == "expiration" {
		until, err := strconv.ParseInt(e.Tags[1][1], 10, 64)
		if err != nil || until <= time.Now().Unix() {
			return p, "", errInvalid
		}
		e.Tags = e.Tags[:1]
	}
	if !addressed(e, to.Public()) {
		return p, "", errInvalid
	}
	seal, err := decrypt(e, to)
	if err != nil || seal.Kind != 13 || len(seal.Tags) != 0 || expected != "" && expected != seal.PubKey.Hex() || !seal.VerifySignature() {
		return p, "", errInvalid
	}
	// Check the received author before any library normalization of the rumor.
	rumor, err := decrypt(seal, to)
	if err != nil || rumor.Kind != 14 || rumor.PubKey != seal.PubKey || rumor.Sig != [64]byte{} || !addressed(rumor, to.Public()) || json.Unmarshal([]byte(rumor.Content), &p) != nil {
		return p, "", errInvalid
	}
	return p, seal.PubKey.Hex(), nil
}

type partial struct {
	at     time.Time
	pieces [][]byte
	got    int
}
type assembly map[string]*partial

func newAssembly() assembly { return make(assembly) }
func (a assembly) add(author string, p part, now time.Time) []byte {
	if len(p.Hash) != 64 || p.Count < 1 || p.Count > protocol.MaxPacket/chunk || p.Index < 0 || p.Index >= p.Count || len(p.Data) == 0 || len(p.Data) > chunk || p.Index < p.Count-1 && len(p.Data) != chunk {
		return nil
	}
	if p.Count == 1 {
		if digest(p.Data) == p.Hash {
			return p.Data
		}
		return nil
	}
	for key, item := range a {
		if now.Sub(item.at) > 15*time.Minute {
			delete(a, key)
		}
	}
	k := author + p.Hash
	b := a[k]
	if b == nil {
		if len(a) >= 32 {
			return nil
		}
		b = &partial{at: now, pieces: make([][]byte, p.Count)}
		a[k] = b
	}
	if p.Count != len(b.pieces) || b.pieces[p.Index] != nil {
		return nil
	}
	b.pieces[p.Index] = p.Data
	b.got++
	if b.got != p.Count {
		return nil
	}
	delete(a, k)
	raw := bytes.Join(b.pieces, nil)
	if digest(raw) != p.Hash {
		return nil
	}
	return raw
}
