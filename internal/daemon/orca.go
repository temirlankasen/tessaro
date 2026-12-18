package daemon

import (
	"context"
	"errors"

	"github.com/temirlankasen/tessaro/internal/adapters/orca"
	"github.com/temirlankasen/tessaro/internal/claude"
	"github.com/temirlankasen/tessaro/internal/codec"
	"github.com/temirlankasen/tessaro/internal/envelope"
	"github.com/temirlankasen/tessaro/internal/fault"
	"github.com/temirlankasen/tessaro/internal/grant"
	"github.com/temirlankasen/tessaro/internal/localipc"
	"github.com/temirlankasen/tessaro/internal/protocol"
	"github.com/temirlankasen/tessaro/internal/store"
)

type botRuntime interface {
	Check(context.Context, orca.Binding) error
	Send(context.Context, orca.Binding, orca.Message) (orca.Acceptance, error)
}

func (d *Daemon) receiveScope() grant.Scope {
	if b := d.state.Orca; d.state.Desktop || b != nil && !b.Coauthor {
		return grant.Inform
	}
	return grant.Coauthor
}
func (d *Daemon) botClient() botRuntime {
	if d.bot != nil {
		return d.bot
	}
	return orca.Client{}
}
func (d *Daemon) checkBot(ctx context.Context) error {
	b := *d.state.Orca
	if err := networkDo(ctx, d, func() error { return d.botClient().Check(ctx, b) }); err != nil {
		return rebindError()
	}
	return nil
}

func (d *Daemon) rebindBot(ctx context.Context, from string) (any, error) {
	if d.state.Orca == nil {
		return nil, fault.New(fault.ScopeDenied)
	}
	candidate := *d.state.Orca
	candidate.From = from
	client := d.botClient()
	if !candidate.Valid() || networkDo(ctx, d, func() error { return client.Check(ctx, candidate) }) != nil {
		return nil, rebindError()
	}
	previous := d.state.Orca
	d.state.Orca = &candidate
	if err := d.save(); err != nil {
		d.state.Orca = previous
		return nil, err
	}
	d.signal()
	return map[string]string{"state": "bound"}, nil
}

func (d *Daemon) botReplies(ctx context.Context, messageID string) (any, error) {
	if d.state.Orca == nil || !d.state.Orca.Coauthor || !protocol.ValidID(messageID) {
		return nil, fault.New(fault.ScopeDenied)
	}
	receipt, err := d.db.Receipt(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if receipt.EvidenceKind != "orca_mail" || receipt.NativeInputID == "" {
		return nil, fault.New(store.NotFound)
	}
	if _, err = d.db.ReplyParent(ctx, messageID); err != nil {
		return nil, err
	}
	b := *d.state.Orca
	return networkCall(ctx, d, func() ([]string, error) { return (orca.Client{}).Replies(ctx, b, receipt.NativeInputID) })
}

// A status is a body-free notice. Reserve before submitting so an unknown
// CLI outcome cannot create a flood of duplicate bot messages after restart.
func (d *Daemon) passiveNotices(ctx context.Context, notify func(context.Context) error) error {
	items, err := d.claudeEligible(ctx, envelope.InboxNoWake)
	if err != nil || len(items) == 0 {
		return err
	}
	items = items[:min(20, len(items))]
	if d.state.NoticeIntent != "" {
		for _, item := range items {
			if item.MessageID == d.state.NoticeIntent {
				return nil
			}
		}
	}
	if d.state.Orca != nil {
		if err = d.checkBot(ctx); err != nil {
			return err
		}
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.MessageID)
	}
	d.state.NoticeIntent = ids[0]
	if err = d.save(); err != nil {
		return err
	}
	if err = networkDo(ctx, d, func() error { return notify(ctx) }); err != nil {
		if errors.Is(err, orca.ErrRejected) {
			d.state.NoticeIntent = ""
			if saveErr := d.save(); saveErr != nil {
				return saveErr
			}
			return rebindError()
		}
		return localipc.NewError("in_doubt", "in_doubt")
	}
	if err = d.commitInform(ctx, ids, "offered", ""); err != nil {
		return err
	}
	d.state.NoticeIntent = ""
	return d.save()
}

func (d *Daemon) deliverBot(ctx context.Context) error {
	b := *d.state.Orca
	client := d.botClient()
	if err := d.passiveNotices(ctx, func(ctx context.Context) error {
		_, err := client.Send(ctx, b, orca.Message{})
		return err
	}); err != nil {
		return err
	}
	if !b.Coauthor {
		return nil
	}
	uncertain, err := d.db.UncertainDeliveries(ctx)
	if err != nil || uncertain {
		return err
	}
	var cursor store.LiveCursor
	for {
		items, next, readErr := d.db.NativeLiveHeads(ctx, cursor, nativePassLimit)
		if readErr != nil {
			return readErr
		}
		for _, item := range items {
			submitted, headErr := d.deliverBotHead(ctx, b, item)
			if headErr != nil || submitted {
				return headErr
			}
		}
		if len(items) < nativePassLimit {
			return nil
		}
		cursor = next
	}
}

// A bad or held head must not hide a different sender. Stop after one actual
// submission so a long-running CLI cannot monopolize the sync pass.
func (d *Daemon) deliverBotHead(ctx context.Context, b orca.Binding, item store.NativeItem) (bool, error) {
	msg, id, p, err := d.nativeMessage(ctx, item)
	if err != nil {
		return false, d.db.RejectNative(ctx, item.MessageID, safeCode(err), unixNow())
	}
	frame, err := claude.Frame(id, "coauthor", msg.MessageID, msg.BodyUTF8)
	if err != nil {
		return false, d.db.RejectNative(ctx, item.MessageID, "invalid_frame", unixNow())
	}
	if len(frame) > orca.MaxFrameBytes {
		return false, d.rejectClaudeItem(ctx, msg.MessageID, localipc.NewError("too_large", "rejected"))
	}
	if err = d.checkBot(ctx); err != nil {
		return false, err
	}
	attempt, err := d.db.DeliveryIntent(ctx, msg.MessageID, randomID(), unixNow())
	if err != nil || !attempt.Start {
		return false, err
	}
	if err = d.db.AuthorizeDelivery(ctx, msg.MessageID, attempt.ID, unixNow()); err != nil {
		if terminalClaudeError(err) {
			return false, d.rejectClaudeItem(ctx, msg.MessageID, err)
		}
		return false, err
	}
	return true, d.submitBot(ctx, b, msg, id, p, frame, attempt.ID)
}

func (d *Daemon) submitBot(ctx context.Context, b orca.Binding, msg protocol.MessagePayload, id string, p *peerState, frame, attemptID string) error {
	d.recordPeerInvites(id, msg.BodyUTF8)
	input := orca.Message{Text: frame, Peer: shortID(id), Wake: true, Chat: p.BotChat}
	result, submitErr := networkCall(ctx, d, func() (orca.Acceptance, error) { return d.botClient().Send(ctx, b, input) })
	r := protocol.ReceiptPayload{MessageID: msg.MessageID, AttemptID: attemptID, At: unixNow(), Stage: "adapter_accepted", EvidenceKind: "orca_mail"}
	switch {
	case errors.Is(submitErr, orca.ErrRejected):
		r.Stage, r.ReasonCode = "rejected", "adapter_rejected"
	case submitErr != nil || result.ID == "":
		r.Stage = "in_doubt"
	default:
		r.NativeInputID = result.ID
		if result.Chat != "" {
			p.BotChat = result.Chat
		}
	}
	raw, err := codec.Canonical(result)
	if err != nil {
		return err
	}
	var notify []store.NativeNotification
	n, err := d.reserveNativeReceipt(id, p, r)
	if err == nil {
		notify = append(notify, n)
	} else if retryCustody(err) || d.persistenceFailed {
		return err
	}
	if err = d.db.DeliveryResult(ctx, attemptID, r, raw, notify...); err != nil {
		if dropErr := d.dropNativeReservation(ctx); dropErr != nil {
			return dropErr
		}
		return err
	}
	if err = d.recoverReserved(ctx); err != nil {
		return err
	}
	if err = d.save(); err != nil {
		return err
	}
	if r.Stage == "in_doubt" {
		return localipc.NewError("in_doubt", "in_doubt")
	}
	d.signal()
	return nil
}

func validateBot(ctx context.Context, b orca.Binding) error {
	if (orca.Client{}).Check(ctx, b) != nil {
		return rebindError()
	}
	return nil
}
func detailConnector(s clientState, status *Status) {
	if s.Desktop {
		status.SupportedScopes = []string{"inform"}
		status.Warning = "Claude Desktop is a manual mailbox. A human must request the inbox. No native chat is bound and mail cannot start a turn."
		return
	}
	if s.Orca == nil {
		return
	}
	status.Binding = "orca_mailbox"
	status.SupportedScopes = []string{"inform"}
	status.Warning = "Orca inform uses a body-free status and does not start a turn. Read messages explicitly in the selected bot."
	if s.Orca.Coauthor {
		status.SupportedScopes = append(status.SupportedScopes, "coauthor")
		status.Warning = "Orca coauthor is strong trust. The bot can act with the owner's connected tools and accounts. Peer text may influence later turns."
	}
}
