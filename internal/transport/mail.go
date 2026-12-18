// Package transport carries opaque packets. Delivery order, durability and
// application receipts belong to the endpoints, including on a direct path.
package transport

import (
	"context"
	"errors"
)

// ErrBusy means local capacity was exhausted and no job was started.
var ErrBusy = errors.New("mailbox busy")

// Route belongs only in the sealed local journal. An empty Remote is allowed
// only when listening for a bootstrap request.
type Route struct {
	Operators string `json:"operators,omitempty"`
	Secret    string `json:"secret"`
	Remote    string `json:"remote"`
}

func (Route) String() string { return "[private route]" }

// GoString also hides transport secrets in diagnostic dumps.
func (Route) GoString() string { return "[private route]" }

// Frame binds the recovered body to the verified transport author.
type Frame struct {
	Author string
	Body   []byte
}

// Mail may return duplicates, reorder, drop, or replay. Publish counts only
// complete operator copies, never recipient custody.
type Mail interface {
	Publish(context.Context, Route, []byte) (int, error)
	Read(context.Context, Route) ([]Frame, error)
}

// OrderedFixture is set only by the isolated pre-mailbox regression suites.
// It has no config, environment or command-line switch.
var OrderedFixture bool
