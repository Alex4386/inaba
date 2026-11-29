package host

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A WebSocket over a direct connection reaches the host's handler as one through the relay
// does, and a message larger than a channel message crosses whole, both ways.
func TestSocketOverDataChannel(t *testing.T) {
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/echo" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(-1)
		for {
			typ, msg, err := c.Read(r.Context())
			if err != nil || c.Write(r.Context(), typ, msg) != nil {
				return
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	_, _ = pc.CreateDataChannel("init", nil)
	offer, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	ans, err := newPeers(echo).Connect(ctx, &inabav1.ConnectRequest{OfferSdp: pc.LocalDescription().SDP})
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.AnswerSdp}); err != nil {
		t.Fatal(err)
	}

	open := func(path string) *datachannel.DataChannel {
		t.Helper()
		dc, err := pc.CreateDataChannel(socketLabel, nil)
		if err != nil {
			t.Fatal(err)
		}
		opened := make(chan struct{})
		dc.OnOpen(func() { close(opened) })
		select {
		case <-opened:
		case <-ctx.Done():
			t.Fatal("the channel did not open")
		}
		raw, err := dc.DetachWithDeadline()
		if err != nil {
			t.Fatal(err)
		}
		ch := raw.(*datachannel.DataChannel)
		if _, err := ch.WriteDataChannel([]byte(path), true); err != nil {
			t.Fatal(err)
		}
		return ch
	}
	read := func(ch *datachannel.DataChannel) string {
		t.Helper()
		buf := make([]byte, 64<<10)
		n, _, err := ch.ReadDataChannel(buf)
		if err != nil {
			t.Fatal(err)
		}
		return string(buf[:n])
	}

	if got := read(open("/v1/nowhere")); got != `{"error":"404 Not Found"}` {
		t.Fatalf("a socket the host does not serve: %s", got)
	}
	ch := open("/v1/echo")
	if got := read(ch); got != `{"ok":true}` {
		t.Fatalf("opening: %s", got)
	}
	big := bytes.Repeat([]byte("x"), 40_000)
	for off := 0; off < len(big); off += 10_000 {
		flag := byte(0)
		if off+10_000 >= len(big) {
			flag = chunkFinal
		}
		if _, err := ch.WriteDataChannel(append([]byte{flag}, big[off:off+10_000]...), false); err != nil {
			t.Fatal(err)
		}
	}
	var back []byte
	for {
		chunk := read(ch)
		back = append(back, chunk[1:]...)
		if chunk[0]&chunkFinal != 0 {
			if chunk[0]&chunkText != 0 {
				t.Fatal("a binary message came back as text")
			}
			break
		}
	}
	if !bytes.Equal(back, big) {
		t.Fatalf("echoed %d bytes, want %d", len(back), len(big))
	}
}
