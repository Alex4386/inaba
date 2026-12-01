package browser

import (
	"crypto/sha1"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
)

// A browser that takes the connection and then answers nothing fails the call in time, rather than
// holding it, and every call waiting on it, for good.
func TestABrowserThatNeverAnswersFailsInTime(t *testing.T) {
	cdpTimeout = 300 * time.Millisecond
	t.Cleanup(func() { cdpTimeout = 15 * time.Second })
	// The handshake, by hand (rod's client is as plain), then silence.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(sum[:]) + "\r\n\r\n")
		buf.Flush()
		_, _ = io.Copy(io.Discard, conn)
	}))
	t.Cleanup(srv.Close)
	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	// Connecting asks it something: that, too, gives up.
	start := time.Now()
	if _, err := dial(u); err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("dial: %v after %v", err, time.Since(start))
	}
	// One connected anyway, as by a browser that went quiet later, fails a state in time. Its client
	// is made directly: Connect would wait on the silent browser in a goroutine of its own, racing this one.
	b := rod.New().Client(cdp.New().Start(cdp.MustConnectWS(u))).NoDefaultDevice()
	done := make(chan error, 1)
	go func() {
		_, err := state(&instance{browser: b})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a browser that answers nothing gave a state")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("asking a browser that answers nothing did not end")
	}
}
