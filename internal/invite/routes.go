package invite

import (
	"crypto/ed25519"
	"encoding/base64"
	"strconv"

	"github.com/temirlankasen/tessaro/internal/codec"
	ptcrypto "github.com/temirlankasen/tessaro/internal/crypto"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

// Origin is a reserved paste-only namespace. No HTTP request uses this URL.
const Origin = "https://tessaro.invalid"

// Operators identifies the exact release-pinned set, in canonical order.
const Operators = "123"

// Routes is covered by the session signature of its descriptor or claim.
type Routes struct {
	Epoch     uint64 `json:"epoch"`
	Operators string `json:"operators"`
	Address   string `json:"address"`
}

func (r *Routes) valid() bool {
	return r != nil && r.Epoch == 1 && r.Operators == Operators && nostrmail.Valid(r.Address)
}

func (l Link) matches(d Descriptor) bool {
	if l.id != d.InviteID {
		return false
	}
	if d.Version == 1 {
		return transport.OrderedFixture && l.origin == d.RelayOrigin && l.box == ""
	}
	return d.Version == 2 && l.origin == Origin && d.Bootstrap == l.box && d.ExpiresAt == l.until && d.Routes.valid()
}

// Bootstrap returns the invitation-only public address and expiry.
func (l Link) Bootstrap() (string, int64) { return l.box, l.until }

func (l Link) suffix() string {
	if l.box == "" {
		return ""
	}
	return "&exp=" + strconv.FormatInt(l.until, 10) + "&box=" + l.box + "&ops=" + Operators
}

// Request is a capability-possession proof for a temporary reply address.
// It cannot authorize a claim, a grant or a peer binding.
type Request struct {
	ID      string `json:"id"`
	Nonce   string `json:"nonce"`
	Address string `json:"address"`
	Hash    string `json:"hash"`
	Until   int64  `json:"until"`
}

// RequestProof signs a domain-separated descriptor request with ik.
func (l Link) RequestProof(address, nonce string) (string, error) {
	if l.box == "" || l.secrets == nil || !nostrmail.Valid(address) || !validNonce(nonce) {
		return "", fault.New(fault.InvalidInvite)
	}
	raw, err := codec.Canonical(Request{l.id, nonce, address, l.descriptorHash, l.until})
	if err != nil {
		return "", err
	}
	return ptcrypto.Sign(raw, "request/"+l.id, ptcrypto.InviteProofType, ed25519.NewKeyFromSeed(l.secrets.signingSeed[:]))
}
func validNonce(n string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(n)
	return err == nil && len(b) == 16 && base64.RawURLEncoding.EncodeToString(b) == n
}

// VerifyRequest binds the nonce and the authenticated Nostr return address.
func (l Link) VerifyRequest(proof, address string, now int64) (Request, error) {
	var r Request
	if l.box == "" || l.secrets == nil || now >= l.until || len(proof) > 2048 {
		return r, fault.New(fault.InvalidInvite)
	}
	key := ed25519.NewKeyFromSeed(l.secrets.signingSeed[:])
	raw, err := ptcrypto.Verify(proof, "request/"+l.id, ptcrypto.InviteProofType, ed25519.PublicKey(key[32:]))
	if err != nil || codec.Decode(raw, 1024, &r) != nil || r.ID != l.id || r.Hash != l.descriptorHash || r.Address != address || !nostrmail.Valid(address) || !validNonce(r.Nonce) || r.Until != l.until {
		return Request{}, fault.New(fault.InvalidInvite)
	}
	return r, nil
}
