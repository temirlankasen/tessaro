package invite

import (
	"github.com/temirlankasen/tessaro/internal/transport/nostrmail"
	"strings"
	"testing"
)

func TestMailRoutePinsAndRequest(t *testing.T) {
	f := newInviteFixture(t)
	d := f.descriptor
	d.Version = 2
	d.InviteID, d.EnrollmentVoucher, d.RelayOrigin = "", "", ""
	_, d.Bootstrap = nostrmail.Generate()
	_, box := nostrmail.Generate()
	d.Routes = &Routes{Epoch: 1, Operators: Operators, Address: box}
	d.RoutingKey, d.MailboxKey = f.inviter.cert.SigningKey, f.inviter.cert.SigningKey
	l, packet, err := Create(d, f.inviter.sign, testNow)
	if err != nil {
		t.Fatal(err)
	}
	_, temp := nostrmail.Generate()
	proof, err := l.RequestProof(temp, strings.Repeat("A", 22))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.VerifyRequest(proof, box, testNow); err == nil {
		t.Fatal("redirected request")
	}
	if _, err = l.VerifyRequest(proof, temp, d.ExpiresAt); err == nil {
		t.Fatal("expired request")
	}
	changed, err := ParseLink(strings.Replace(l.SecretURL(), d.Bootstrap, temp, 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = OpenDescriptor(changed, packet, d.PublisherManifestHash, testNow); err == nil {
		t.Fatal("unsigned route")
	}
	d.Routes.Epoch = 0
	if _, _, err = Create(d, f.inviter.sign, testNow); err == nil {
		t.Fatal("invalid route version")
	}
}
