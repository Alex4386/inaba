// Package threadmcp serves a module's MCP tools to each thread's agent on loopback,
// at a path that names the thread the tools act for.
package threadmcp

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is a module's tools on 127.0.0.1, one MCP server per call.
type Server struct {
	listener net.Listener
	token    string
}

// Serve opens the tools' address. serverFor builds the server for one call; the thread it
// acts for is r.PathValue("thread").
func Serve(serverFor func(*http.Request) *mcp.Server) (*Server, error) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s := &Server{token: hex.EncodeToString(b)}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.listener = l
	handler := mcp.NewStreamableHTTPHandler(serverFor, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("/{token}/{thread}/mcp", func(w http.ResponseWriter, r *http.Request) {
		// The token keeps other local users out.
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(s.token)) != 1 {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
	go func() { _ = http.Serve(l, mux) }()
	return s, nil
}

// URL is where the thread's agent reaches the tools.
func (s *Server) URL(threadID string) string {
	return "http://" + s.listener.Addr().String() + "/" + s.token + "/" + threadID + "/mcp"
}

// Close stops serving.
func (s *Server) Close() error { return s.listener.Close() }
