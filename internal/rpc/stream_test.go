package rpc

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestFillFromURL(t *testing.T) {
	req := &inabav1.AttachShellRequest{}
	// Proto names and JSON names both work; the last of repeated values wins.
	if err := fill(req, map[string][]string{"thread_id": {"t"}, "shellId": {"s"}, "cols": {"1", "120"}}); err != nil || req.ThreadId != "t" || req.ShellId != "s" || req.Cols != 120 {
		t.Fatalf("fill: %v %v", req, err)
	}
	for _, bad := range []map[string][]string{{"nope": {"x"}}, {"cols": {"-1"}}, {"cols": {"wide"}}} {
		if err := fill(&inabav1.AttachShellRequest{}, bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestHTTPStatus(t *testing.T) {
	for code, want := range map[connect.Code]int{connect.CodeNotFound: 404, connect.CodePermissionDenied: 403, connect.CodeInvalidArgument: 400, connect.CodeInternal: 500} {
		if got := HTTPStatus(code); got != want {
			t.Errorf("%v: %d", code, got)
		}
	}
}

// echoStream serves a stream that sends its request back, then ends as the shell id says.
func echoStream(t *testing.T) *httptest.Server {
	server := connect.NewServer()
	server.Register(connect.Method{
		Spec: connect.Spec{Procedure: "/test.S/Watch", StreamType: connect.StreamTypeServer},
		Handler: func(_ context.Context, _ connect.Spec, st connect.ServerStream) error {
			req := &inabav1.AttachShellRequest{}
			if err := st.Receive(req); err != nil {
				return err
			}
			if req.ShellId == "refuse" {
				return connect.NewError(connect.CodePermissionDenied, "no")
			}
			if err := st.Send(req); err != nil {
				return err
			}
			if req.ShellId == "fail" {
				return connect.NewError(connect.CodeNotFound, "gone")
			}
			return nil
		},
	})
	mux := http.NewServeMux()
	mux.Handle("GET /t/{thread_id}", serveStream(server, Stream{Pattern: "GET /t/{thread_id}", Procedure: "/test.S/Watch", Request: func() proto.Message { return &inabav1.AttachShellRequest{} }}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string, events bool) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if events {
		req.Header.Set("Accept", "text/event-stream")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestStreamPathWinsOverQuery(t *testing.T) {
	srv := echoStream(t)
	// threadId and thread_id are one field; whichever map order, the path's value is the one taken.
	for range 20 {
		_, body := get(t, srv.URL+"/t/fromPath?threadId=fromQuery&thread_id=fromQuery", false)
		if !strings.Contains(body, `"fromPath"`) || strings.Contains(body, "fromQuery") {
			t.Fatalf("body = %s", body)
		}
	}
}

func TestStreamFraming(t *testing.T) {
	srv := echoStream(t)
	data := func(body string) []string {
		var out []string
		for _, l := range strings.Split(body, "\n") {
			if v, ok := strings.CutPrefix(l, "data: "); ok {
				out = append(out, v)
			}
		}
		return out
	}
	echoed := func(line string) string {
		m := &inabav1.AttachShellRequest{}
		if err := protojson.Unmarshal([]byte(line), m); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return m.ThreadId
	}

	// SSE: a message is one data line and a blank line; a clean end says so.
	_, body := get(t, srv.URL+"/t/a", true)
	if d := data(body); len(d) != 2 || echoed(d[0]) != "a" || !strings.HasSuffix(body, "\n\nevent: end\ndata: {}\n\n") {
		t.Fatalf("sse = %q", body)
	}
	// A failure after the first message is an error event.
	_, body = get(t, srv.URL+"/t/a?shellId=fail", true)
	if !strings.HasSuffix(body, "event: error\ndata: {\"code\":\"not_found\",\"message\":\"gone\"}\n\n") {
		t.Fatalf("sse failure = %q", body)
	}
	// NDJSON: a line a message, and a failure a last line holding the error.
	_, body = get(t, srv.URL+"/t/a?shellId=fail", false)
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) != 2 || echoed(lines[0]) != "a" || lines[1] != `{"error":{"code":"not_found","message":"gone"}}` {
		t.Fatalf("ndjson failure = %q", body)
	}
	// One that fails before sending anything answers with the status and the error alone.
	if code, body := get(t, srv.URL+"/t/a?shellId=refuse", true); code != http.StatusForbidden || !strings.Contains(body, `"permission_denied"`) {
		t.Fatalf("refused = %d %q", code, body)
	}
}
