// Package direct transports immutable Tessaro packets over a single ordered
// WebRTC data channel. Only the daemon authenticates a peer or acknowledges mail.
package direct

import (
	"bytes"
	"crypto/sha256"

	"github.com/temirlankasen/tessaro/internal/protocol"
)

const (
	chunk    = 12 << 10
	header   = sha256.Size + 2
	maxParts = (protocol.MaxPacket + chunk - 1) / chunk
)

func split(data []byte) [][]byte {
	if len(data) == 0 || len(data) > protocol.MaxPacket {
		return nil
	}
	sum := sha256.Sum256(data)
	count := (len(data) + chunk - 1) / chunk
	if count < 1 || count > 255 {
		return nil
	}
	frames := make([][]byte, count)
	for i := range frames {
		f := make([]byte, header, header+chunk)
		copy(f, sum[:])
		f[32], f[33] = byte(i), byte(count)
		frames[i] = append(f, data[i*chunk:min((i+1)*chunk, len(data))]...)
	}
	return frames
}

// A single ordered writer permits one bounded assembly. A broken stream
// never hands partial data to the envelope validator.
type assembly struct {
	sum         [32]byte
	next, count int
	data        []byte
}

func (a *assembly) push(f []byte) []byte {
	if len(f) <= header || len(f) > header+chunk {
		*a = assembly{}
		return nil
	}
	index, count := int(f[32]), int(f[33])
	if index == 0 {
		*a = assembly{count: count}
		copy(a.sum[:], f[:32])
	}
	if index != a.next || count < 1 || count > maxParts || index >= count || count != a.count ||
		!bytes.Equal(a.sum[:], f[:32]) || index < count-1 && len(f) != header+chunk || len(a.data)+len(f)-header > protocol.MaxPacket {
		*a = assembly{}
		return nil
	}
	a.data = append(a.data, f[header:]...)
	a.next++
	if a.next != count {
		return nil
	}
	data, sum := a.data, a.sum
	*a = assembly{}
	if sha256.Sum256(data) != sum {
		return nil
	}
	return data
}
