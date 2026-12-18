package daemon

import (
	"context"
	"crypto/rand"
	"encoding/base64"

	"github.com/temirlankasen/tessaro/internal/codec"
	peercrypto "github.com/temirlankasen/tessaro/internal/crypto"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/grant"
	"github.com/temirlankasen/tessaro/internal/invite"
	"github.com/temirlankasen/tessaro/internal/transport"
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
)

type bootstrapMessage struct {
	Proof      string              `json:"proof,omitempty"`
	Nonce      string              `json:"nonce,omitempty"`
	Descriptor *invite.Packet      `json:"descriptor,omitempty"`
	Claim      *invite.ClaimPacket `json:"claim,omitempty"`
}

func mailNonce() string {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(nonce[:])
}
func routes(address string) *invite.Routes {
	return &invite.Routes{Epoch: 1, Operators: invite.Operators, Address: address}
}

func (d *Daemon) createMailInvite(ctx context.Context, lifetime int64, mailOnly bool) (any, error) {
	now := unixNow()
	secret, box := nostrmail.Generate()
	pair, address := nostrmail.Generate()
	descriptor := invite.Descriptor{Version: 2, Inviter: d.state.Chain, ForwardScope: d.receiveScope(), ReturnScope: grant.Coauthor,
		Bootstrap: box, Routes: routes(address), NotBefore: now, ExpiresAt: min(now+lifetime, d.cert.ExpiresAt), MaxUses: 1,
		PublisherManifestHash: previewManifest, RoutingKey: d.routingPublic(), MailboxKey: d.routingPublic()}
	link, packet, err := invite.Create(descriptor, d.signingKey(), now)
	if err != nil {
		return nil, err
	}
	descriptor.InviteID = link.ID()
	entry := &issuedInvite{MailOnly: mailOnly, URL: link.SecretURL(), Descriptor: descriptor, Packet: packet, BootstrapSecret: secret, PairSecret: pair}
	d.state.Issued[link.ID()] = entry
	if err = d.save(); err != nil {
		return nil, err
	}
	if err = d.db.CreateInvite(ctx, link.ID(), descriptor.ExpiresAt); err != nil {
		return nil, err
	}
	d.signal()
	return d.invitationResult(entry, false), nil
}

func (d *Daemon) joinMail(link invite.Link, capability string, mailOnly bool) (any, error) {
	box, until := link.Bootstrap()
	raw := link.SecretURL()
	if box == "" {
		return nil, invalidHandshake()
	}
	if j := d.state.Joining[link.ID()]; j != nil {
		if j.Terminal || j.MailOnly != mailOnly || j.URL != raw && j.URLDigest != peercrypto.Digest([]byte(raw)) {
			return nil, fault.New(fault.Conflict)
		}
		if j.NativeProof && capability != "" {
			j.capability = capability
		}
		d.signal()
		result := map[string]string{"state": joinState(j)}
		if j.Descriptor.Inviter.Session != "" {
			result["peer"] = peerID(j.Descriptor.Inviter)
		}
		return result, nil
	}
	if now := unixNow(); until <= now || until > now+invite.MaxLifetime {
		return nil, fault.New(fault.Expired)
	}
	if d.activeJoins() >= 32 {
		return nil, fault.New(fault.BudgetExceeded)
	}
	if err := d.journalRoom(); err != nil {
		return nil, err
	}
	secret, address := nostrmail.Generate()
	nonce := mailNonce()
	proof, err := link.RequestProof(address, nonce)
	if err != nil {
		return nil, err
	}
	// Waiting is local custody of the owner's request only. No peer or grant
	// exists before the pinned descriptor has been opened.
	d.state.Joining[link.ID()] = &joiningInvite{MailOnly: mailOnly, URL: raw, Descriptor: invite.Descriptor{Version: 2, InviteID: link.ID(), ExpiresAt: until, Bootstrap: box},
		Temporary: secret, Nonce: nonce, Proof: proof, NativeProof: capability != "", capability: capability}
	if err = d.save(); err != nil {
		return nil, err
	}
	d.signal()
	return map[string]string{"state": "waiting_inviter"}, nil
}

func (d *Daemon) bootstrap(ctx context.Context, r transport.Route, msg bootstrapMessage) error {
	data, err := codec.Canonical(msg)
	if err != nil {
		return err
	}
	_, err = d.publishMail(ctx, r, data, true)
	return err
}

func (d *Daemon) syncMailInvite(ctx context.Context, i *issuedInvite) error {
	if i.Terminal || i.Sent {
		return nil
	}
	if i.Claim != nil {
		if p := d.state.Peers[peerID(i.Claim.Claimant)]; p == nil || replaced(p, i) || p.IncomingRevoked || p.Revoked {
			return fault.New(fault.Revoked)
		}
		return d.finishInvite(ctx, i)
	}
	if unixNow() >= i.Descriptor.ExpiresAt {
		return fault.New(fault.Expired)
	}
	if err := d.db.CreateInvite(ctx, i.Descriptor.InviteID, i.Descriptor.ExpiresAt); err != nil {
		return err
	}
	link, err := invite.ParseLink(i.URL)
	if err != nil {
		return err
	}
	r := transport.Route{Secret: i.BootstrapSecret}
	frames, err := d.mail.Read(ctx, r)
	for _, f := range frames {
		var msg bootstrapMessage
		if codec.Decode(f.Body, invite.MaxPacketBytes+1024, &msg) != nil || msg.Descriptor != nil || msg.Nonce != "" {
			continue
		}
		now := unixNow()
		if msg.Claim == nil {
			request, proofErr := link.VerifyRequest(msg.Proof, f.Author, now)
			if proofErr != nil {
				continue
			}
			r.Remote = request.Address
			if sendErr := d.bootstrap(ctx, r, bootstrapMessage{Nonce: request.Nonce, Descriptor: &i.Packet}); sendErr != nil {
				err = sendErr
			}
			continue
		}
		if msg.Proof != "" {
			continue
		}
		// An invalid internet submission cannot terminate a locally issued invite.
		claim, claimErr := invite.OpenClaim(link, i.Descriptor, *msg.Claim, d.key, "", 1, now)
		if claimErr != nil || claim.Routes == nil || claim.Routes.Address != f.Author || d.checkPeerBinding(claim.Claimant, claim.RoutingKey) != nil {
			continue
		}
		return d.acceptClaim(ctx, i, link, *msg.Claim, now)
	}
	return err
}

func (d *Daemon) syncMailJoin(ctx context.Context, j *joiningInvite) error {
	if j.Terminal || j.AckSent {
		return nil
	}
	if j.Temporary != "" {
		if unixNow() >= j.Descriptor.ExpiresAt {
			return fault.New(fault.Expired)
		}
		if err := d.readDescriptor(ctx, j); err != nil || j.Temporary != "" {
			return err
		}
	}
	p := d.state.Peers[peerID(j.Descriptor.Inviter)]
	if p == nil || p.IncomingRevoked || p.Revoked || !p.hasIncoming(grant.Hash(j.Claim.ReturnGrant)) {
		return fault.New(fault.Revoked)
	}
	if err := d.installGrant(ctx, j.Claim.ReturnGrant, d.state.Chain, p.Chain); err != nil {
		return err
	}
	if j.nextSend > unixNow() {
		return nil
	}
	if j.Complete {
		if j.Ack == nil || j.Ack.Header.ExpiresAt <= unixNow() {
			return fault.New(fault.Expired)
		}
		copies, err := d.publish(ctx, p, *j.Ack)
		if err == nil && copies > 0 {
			j.AckSent = true
			return d.save()
		}
		return err
	}
	if unixNow() >= j.Descriptor.ExpiresAt {
		if !j.Claimed {
			return fault.New(fault.Expired)
		}
		return nil
	}
	r := transport.Route{Secret: p.Route.Secret, Remote: j.Descriptor.Bootstrap}
	if err := d.bootstrap(ctx, r, bootstrapMessage{Claim: &j.Packet}); err != nil {
		return err
	}
	j.nextSend = nextBootstrap(&j.Attempts)
	j.Claimed, j.Enrolled = true, true
	return d.save()
}

func (d *Daemon) readDescriptor(ctx context.Context, j *joiningInvite) error {
	link, err := invite.ParseLink(j.URL)
	if err != nil {
		return err
	}
	r := transport.Route{Secret: j.Temporary, Remote: j.Descriptor.Bootstrap}
	frames, readErr := d.mail.Read(ctx, r)
	for _, f := range frames {
		var msg bootstrapMessage
		if f.Author != r.Remote || codec.Decode(f.Body, invite.MaxPacketBytes+1024, &msg) != nil || msg.Nonce != j.Nonce || msg.Descriptor == nil || msg.Claim != nil || msg.Proof != "" {
			continue
		}
		descriptor, inviter, openErr := invite.OpenDescriptor(link, *msg.Descriptor, previewManifest, unixNow())
		if openErr != nil || descriptor.Routes == nil {
			continue
		}
		if descriptor.ForwardScope != grant.Coauthor && descriptor.ForwardScope != grant.Inform || descriptor.ReturnScope != grant.Coauthor {
			return fault.New(fault.ScopeDenied)
		}
		if j.NativeProof {
			if j.capability == "" {
				return rebindError()
			}
			if d.state.Codex != nil {
				if err = d.checkNative(ctx, d.state.Codex.ThreadID); err != nil {
					return err
				}
			}
			if err = d.checkJoinCapability(j.capability); err != nil {
				return err
			}
		}
		if err = d.checkInvitationOrigin(j.URL, ""); err != nil {
			return err
		}
		if err = d.checkPeerBinding(descriptor.Inviter, descriptor.RoutingKey); err != nil {
			return err
		}
		incoming, grantErr := d.issueGrant(inviter)
		if grantErr != nil {
			return grantErr
		}
		secret, address := nostrmail.Generate()
		claim := invite.Claim{Version: 2, InviteID: link.ID(), ClaimID: mailNonce(), Claimant: d.state.Chain,
			Audience: inviter.Binding, RequestedScope: descriptor.ForwardScope, ReturnGrant: incoming, RoutingKey: d.routingPublic(),
			MailboxKey: d.routingPublic(), NotBefore: unixNow(), ExpiresAt: descriptor.ExpiresAt, Routes: routes(address)}
		packet, sealErr := invite.CreateClaim(link, descriptor, claim, d.signingKey(), 1, unixNow())
		if sealErr != nil {
			return sealErr
		}
		p := &peerState{MailOnly: j.MailOnly, Chain: descriptor.Inviter, RoutingKey: descriptor.RoutingKey, Incoming: incoming, Route: transport.Route{Secret: secret, Remote: descriptor.Routes.Address}}
		if err = d.replacePeer(ctx, p); err != nil {
			return err
		}
		j.Descriptor, j.Claim, j.Packet = descriptor, claim, packet
		j.Proof, j.Nonce, j.Temporary, j.capability = "", "", "", ""
		j.nextSend = 0
		j.Attempts = 0
		return d.save()
	}
	if j.nextSend <= unixNow() {
		if err = d.bootstrap(ctx, r, bootstrapMessage{Proof: j.Proof}); err != nil {
			return err
		}
		j.nextSend = nextBootstrap(&j.Attempts)
	}
	return readErr
}
