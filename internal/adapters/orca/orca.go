// Package orca delivers local notices and explicitly trusted coauthor
// questions using a dedicated Orca Run as the stable return mailbox.
package orca

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrUnavailable contains no provider output or message text.
var ErrUnavailable = errors.New("orca mailbox unavailable")

// ErrRejected means the message was definitely not submitted.
var ErrRejected = errors.New("orca submission rejected")

// MaxFrameBytes limits the escaped body accepted by the Orca helper.
const MaxFrameBytes = 128 << 10

// Binding is sealed with the profile. A made-up --from string can send
// a message but cannot receive an answer.
type Binding struct {
	Bot      string `json:"bot"`
	Run      string `json:"run"`
	From     string `json:"from"`
	Coauthor bool   `json:"coauthor"`
}

func identifier(v string) bool {
	return len(v) > 0 && len(v) <= 128 && strings.Trim(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == "" && !strings.HasPrefix(v, "-")
}

// Valid rejects flags, remote selectors, group aliases and bare labels.
func (b Binding) Valid() bool {
	terminal := strings.TrimPrefix(b.From, "term_")
	return identifier(b.Bot) && identifier(b.Run) && strings.HasPrefix(b.Run, "run_") && len(b.Run) > 4 && terminal != b.From && identifier(terminal)
}

// Session is the local MCP selector for this bot.
func (b Binding) Session() string { return "orca-" + b.Bot }

// Message uses an empty Text for a body-free, non-waking notice.
type Message struct {
	Text, Chat, Peer string
	Wake             bool
}

// Acceptance proves only an Orca mail submission.
type Acceptance struct{ ID, Chat string }

// Client executes the installed Orca CLI with a bounded local environment.
type Client struct {
	invoke func(context.Context, []string, string) ([]byte, error)
}

type output struct {
	data []byte
}

func (o *output) Write(p []byte) (int, error) {
	if len(o.data)+len(p) > 1<<20 {
		return 0, ErrUnavailable
	}
	o.data = append(o.data, p...)
	return len(p), nil
}

func (c Client) call(ctx context.Context, args []string, body string, result any) error {
	timeout, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	args = append(args, "--environment", "local", "--json")
	var out []byte
	var err error
	if c.invoke != nil {
		out, err = c.invoke(timeout, args, body)
	} else {
		var cmd *exec.Cmd
		if runtime.GOOS == "linux" {
			cmd = exec.CommandContext(timeout, "orca-ide")
		} else {
			cmd = exec.CommandContext(timeout, "orca")
		}
		// All selectors are validated by the caller. Body content only travels on stdin.
		cmd.Args = append(cmd.Args, args...)
		var buf output
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "USER=" + os.Getenv("USER")}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(body), &buf, io.Discard
		cmd.WaitDelay = time.Second
		err = cmd.Run()
		out = buf.data
	}
	var envelope struct {
		OK    *bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if len(out) > 1<<20 || json.Unmarshal(out, &envelope) != nil || envelope.OK == nil {
		return ErrUnavailable
	}
	// A non-zero exit alone does not tell us whether the effect happened.
	// Only explicit pre-submission refusals may end the attempt as rejected.
	if !*envelope.OK {
		switch envelope.Error.Code {
		case "chat_not_found", "bot_not_found", "invalid_arguments", "no_active_sender_terminal", "invalid_recipient", "message_too_large":
			return ErrRejected
		}
		return ErrUnavailable
	}
	if err != nil || json.Unmarshal(envelope.Result, result) != nil {
		return ErrUnavailable
	}
	return nil
}

// Check requires the original endpoint to be bound to the pinned Run.
func (c Client) Check(ctx context.Context, b Binding) error {
	var result struct {
		RunID string `json:"runId"`
	}
	if !b.Valid() || c.call(ctx, []string{"orchestration", "run-current", "--from", b.From}, "", &result) != nil || result.RunID != b.Run || !c.dedicated(ctx, b.From) {
		return ErrUnavailable
	}
	return nil
}

// Send performs one submission. The daemon fences ambiguous effects.
func (c Client) Send(ctx context.Context, b Binding, msg Message) (Acceptance, error) {
	if !b.Valid() || msg.Wake && !b.Coauthor || msg.Chat != "" && !identifier(msg.Chat) || !identifier("p"+msg.Peer) {
		return Acceptance{}, ErrRejected
	}
	kind, body := "status", "Tessaro: new peer mail is waiting. Read it only if the owner asks."
	args := []string{"orchestration", "send", "--from", b.From, "--run", b.Run, "--to", "bot:" + b.Bot, "--subject", "Tessaro " + msg.Peer, "--body-file", "-"}
	if msg.Wake {
		if msg.Text == "" || len(msg.Text) > MaxFrameBytes || !utf8.ValidString(msg.Text) {
			return Acceptance{}, ErrRejected
		}
		kind, body = "question", msg.Text
		chat := msg.Chat
		if chat == "" {
			chat = "new"
		}
		args = append(args, "--chat", chat)
	}
	var result struct {
		ID        string `json:"id"`
		MessageID string `json:"messageId"`
		ChatID    string `json:"chatId"`
	}
	if err := c.call(ctx, append(args, "--type", kind), body, &result); err != nil {
		return Acceptance{}, err
	}
	if result.MessageID == "" {
		result.MessageID = result.ID
	}
	if !identifier(result.MessageID) || result.ChatID != "" && !identifier(result.ChatID) {
		return Acceptance{}, ErrUnavailable
	}
	return Acceptance{ID: result.MessageID, Chat: result.ChatID}, nil
}

// Replies is an explicit owner read of a dedicated Run. A sender string is
// not proof of identity, so results never auto-forward or create grants.
func (c Client) Replies(ctx context.Context, b Binding, request string) ([]string, error) {
	if !b.Valid() || !identifier(request) {
		return nil, ErrUnavailable
	}
	replies, err := c.readReplies(ctx, b, request, "run:"+b.Run)
	if err != nil || len(replies) > 0 {
		return replies, err
	}
	// Some Orca hosts route the answer to the originating terminal. Only
	// consult that one dedicated mailbox while it still owns the same Run.
	if err = c.Check(ctx, b); err != nil {
		return nil, err
	}
	return c.readReplies(ctx, b, request, b.From)
}

func (c Client) readReplies(ctx context.Context, b Binding, request, terminal string) ([]string, error) {
	var result struct {
		Messages []struct {
			From    string          `json:"from_handle"`
			Body    string          `json:"body"`
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		} `json:"messages"`
	}
	if c.call(ctx, []string{"orchestration", "inbox", "--terminal", terminal, "--full", "--limit", "100"}, "", &result) != nil {
		return nil, ErrUnavailable
	}
	replies := []string{}
	var chats *chatIndex
	for _, m := range result.Messages {
		payload, ok := parseReply(m.Payload)
		if !ok || payload.Request != request || len(m.Body) > 16<<10 {
			continue
		}
		if m.From == "bot:"+b.Bot {
			replies = append(replies, m.Body)
			continue
		}
		// Current Orca routes replies from a chat UUID. Neither the display
		// name nor a matching requestId is sufficient to identify its bot.
		chat, found := strings.CutPrefix(m.From, "orca_session_id:")
		if !found || !identifier(chat) || m.Type != "status" || payload.Answer.From == "" {
			continue
		}
		if chats == nil {
			chats = &chatIndex{}
			if err := c.call(ctx, []string{"bot", "chats", "--bot", b.Bot, "--all"}, "", chats); err != nil {
				return nil, err
			}
		}
		if chats.contains(payload.Answer.From, chat) {
			replies = append(replies, m.Body)
		}
	}
	return replies, nil
}

type replyPayload struct {
	Request string `json:"requestId"`
	Answer  struct {
		From string `json:"from"`
	} `json:"botAnswer"`
}

func parseReply(raw json.RawMessage) (replyPayload, bool) {
	var payload replyPayload
	if len(raw) > 0 && raw[0] == '"' {
		var nested string
		if json.Unmarshal(raw, &nested) != nil {
			return payload, false
		}
		raw = json.RawMessage(nested)
	}
	if json.Unmarshal(raw, &payload) != nil {
		return payload, false
	}
	return payload, payload.Request != ""
}

type chatIndex struct {
	Bot   string `json:"bot"`
	Chats []struct {
		ID   string `json:"id"`
		Home *bool  `json:"home"`
	} `json:"chats"`
}

func (index chatIndex) contains(name, id string) bool {
	if name != index.Bot {
		return false
	}
	for _, chat := range index.Chats {
		if chat.ID == id && chat.Home != nil && !*chat.Home {
			return true
		}
	}
	return false
}
