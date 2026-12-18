package store

import (
	"encoding/json"
	"errors"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"syscall"
	"testing"
)

func TestUnorderedDiskFull(t *testing.T) {
	s := testStore(t)
	f := fixture(t, s)
	r := InboxRequest{Packet: f.packet(t, 1), Mailbox: "mailbox_b", GrantID: "grant_one", Open: f.options, Receipt: f.receipt}
	s.abort = func(step string) error {
		if step == "inbox_receipt" {
			return syscall.ENOSPC
		}
		return nil
	}
	if _, err := s.InboxCommit(t.Context(), r); !errors.Is(err, syscall.ENOSPC) {
		t.Fatal(err)
	}
	s.abort = nil
	if _, err := s.Receipt(t.Context(), f.message.MessageID); !fault.IsCode(err, NotFound) {
		t.Fatal(err)
	}
	if c, err := s.InboxCommit(t.Context(), r); err != nil || c.Duplicate || c.Stage != "receiver_stored" {
		t.Fatal(c, err)
	}
}

func TestUnorderedOperatorStageIsNotPeerCustody(t *testing.T) {
	s := testStore(t)
	f := fixture(t, s)
	if _, err := s.OutboxEnqueue(t.Context(), outgoingRequest(t, f, 1)); err != nil {
		t.Fatal(err)
	}
	o := installReturnGrant(t, s, f)
	body, err := json.Marshal(protocol.ReceiptPayload{MessageID: f.message.MessageID, AttemptID: f.message.MessageID, Stage: "relay_stored", EvidenceKind: "relay_commit", At: testNow})
	if err != nil {
		t.Fatal(err)
	}
	r := returnReply(t, f, o, func(m *protocol.MessagePayload) {
		m.Kind, m.ParentID, m.ReplyTo, m.Hop, m.BodyUTF8 = protocol.Receipt, "", "", 0, string(body)
	})
	r.MailboxSeq = 0
	if c, commitErr := s.InboxCommit(t.Context(), r); commitErr != nil || c.Stage != StageRejected {
		t.Fatal(c, commitErr)
	}
	if _, err = s.OutboxPacket(t.Context(), f.message.MessageID); err != nil {
		t.Fatal(err)
	}
}
