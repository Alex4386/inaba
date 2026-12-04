// Package datachan is a WebRTC data channel as a net.Conn, for HTTP over it: the host serves its API on each
// channel a peer opens (internal/host), and Inaba Yoke's direct connection opens one per request (internal/peerlink).
package datachan

import (
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/pion/datachannel"
)

// MaxMessage is the most one data channel message carries: browsers cap it well below what pion accepts.
const MaxMessage = 16 << 10

// MaxBuffered is how much one channel may have queued and unsent. Every channel shares one SCTP
// queue, so a flood on one (a terminal, a screencast) must not get far ahead of the rest.
const MaxBuffered = 256 << 10

// Addr is a data channel's address, which has none.
type Addr struct{}

func (Addr) Network() string { return "webrtc" }
func (Addr) String() string  { return "datachannel" }

// Conn makes a message-based data channel look like a byte stream.
type Conn struct {
	rwc  datachannel.ReadWriteCloserDeadliner
	rest []byte
	// Set when rwc can say how much it has queued; Write then waits for the reader.
	DC        *datachannel.DataChannel
	low       chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

func NewConn(raw datachannel.ReadWriteCloserDeadliner) *Conn {
	c := &Conn{rwc: raw, low: make(chan struct{}, 1), closed: make(chan struct{})}
	if dc, ok := raw.(*datachannel.DataChannel); ok {
		c.DC = dc
		dc.SetBufferedAmountLowThreshold(MaxBuffered)
		dc.OnBufferedAmountLow(func() {
			select {
			case c.low <- struct{}{}:
			default:
			}
		})
	}
	return c
}

func (c *Conn) Read(p []byte) (int, error) {
	if len(c.rest) == 0 {
		// A read must take a whole message, whatever size the caller asked for.
		buf := make([]byte, 64<<10)
		n, err := c.rwc.Read(buf)
		if err != nil {
			// The browser closed the channel: nothing will drain what a waiting Write queued.
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				c.gone()
			}
			return 0, err
		}
		c.rest = buf[:n]
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *Conn) Write(p []byte) (int, error) {
	for off := 0; off < len(p); off += MaxMessage {
		if err := c.WaitLow(); err != nil {
			return off, err
		}
		if _, err := c.rwc.Write(p[off:min(off+MaxMessage, len(p))]); err != nil {
			return off, err
		}
	}
	return len(p), nil
}

// WaitLow waits while the channel has more queued than MaxBuffered: the reader is behind. It fails once the
// channel is gone, as nothing will drain the queue then.
func (c *Conn) WaitLow() error {
	for c.DC != nil && c.DC.BufferedAmount() > MaxBuffered {
		select {
		case <-c.low:
		case <-c.closed:
			return net.ErrClosed
		}
	}
	return nil
}

func (c *Conn) Close() error {
	c.gone()
	return c.rwc.Close()
}

// gone wakes a Write waiting for the reader: the channel will not drain any more.
func (c *Conn) gone() { c.closeOnce.Do(func() { close(c.closed) }) }

func (c *Conn) LocalAddr() net.Addr  { return Addr{} }
func (c *Conn) RemoteAddr() net.Addr { return Addr{} }

// net/http wakes its own pending reads by setting a past deadline, so these must work.
func (c *Conn) SetReadDeadline(t time.Time) error  { return c.rwc.SetReadDeadline(t) }
func (c *Conn) SetWriteDeadline(t time.Time) error { return c.rwc.SetWriteDeadline(t) }
func (c *Conn) SetDeadline(t time.Time) error {
	_ = c.rwc.SetWriteDeadline(t)
	return c.rwc.SetReadDeadline(t)
}
