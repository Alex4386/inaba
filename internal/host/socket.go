package host

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/coder/websocket"
	"github.com/pion/datachannel"
)

// A WebSocket over the direct connection, so it leaves the relay to when there is none: a data
// channel labelled socketLabel, whose first message is the socket's path. The host dials its own
// handler in memory, so the socket is served, and permitted, exactly as one through the relay.
// Each WebSocket message crosses as chunks of at most maxChannelMessage, whose first byte says
// whether it is text and whether it ends the message; the host's first answer says whether the
// socket opened.
const socketLabel = "ws"

const (
	chunkFinal = 1
	chunkText  = 2
)

func bridgeSocket(raw datachannel.ReadWriteCloserDeadliner, conns chan<- net.Conn) {
	c := newChannelConn(raw)
	defer c.Close()
	if c.dc == nil {
		return
	}
	buf := make([]byte, 64<<10)
	n, _, err := c.dc.ReadDataChannel(buf)
	if err != nil || !strings.HasPrefix(string(buf[:n]), "/") {
		return
	}
	path := string(buf[:n])
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	inMemory := &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		mine, theirs := net.Pipe()
		select {
		case conns <- theirs:
			return mine, nil
		default:
			mine.Close()
			theirs.Close()
			return nil, errors.New("the connection is busy")
		}
	}}}
	ws, res, err := websocket.Dial(ctx, "ws://host"+path, &websocket.DialOptions{HTTPClient: inMemory})
	if err != nil {
		why := err.Error()
		if res != nil {
			why = res.Status
		}
		_ = c.send([]byte(`{"error":`+strconv.Quote(why)+`}`), true)
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(-1)
	if c.send([]byte(`{"ok":true}`), true) != nil {
		return
	}
	go func() {
		defer cancel()
		for {
			typ, msg, err := ws.Read(ctx)
			if err != nil {
				return
			}
			flag := byte(0)
			if typ == websocket.MessageText {
				flag = chunkText
			}
			for off := 0; ; off += maxChannelMessage - 1 {
				end := min(off+maxChannelMessage-1, len(msg))
				f := flag
				if end == len(msg) {
					f |= chunkFinal
				}
				if c.send(append([]byte{f}, msg[off:end]...), false) != nil {
					return
				}
				if end == len(msg) {
					break
				}
			}
		}
	}()
	var msg []byte
	for {
		n, _, err := c.dc.ReadDataChannel(buf)
		if err != nil || n == 0 {
			return
		}
		msg = append(msg, buf[1:n]...)
		if buf[0]&chunkFinal == 0 {
			continue
		}
		typ := websocket.MessageBinary
		if buf[0]&chunkText != 0 {
			typ = websocket.MessageText
		}
		if ws.Write(ctx, typ, msg) != nil {
			return
		}
		msg = msg[:0]
	}
}

// send is one data channel message, waiting as Write does while the browser is behind.
func (c *channelConn) send(b []byte, text bool) error {
	for c.dc.BufferedAmount() > maxChannelBuffered {
		select {
		case <-c.low:
		case <-c.closed:
			return net.ErrClosed
		}
	}
	_, err := c.dc.WriteDataChannel(b, text)
	return err
}
