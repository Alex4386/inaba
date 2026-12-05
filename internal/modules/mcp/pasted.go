package mcp

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// pastedSource is the source of servers read from pasted text.
const pastedSource = "Pasted"

var errPasted = errors.New("no MCP servers in the text: paste a settings file's JSON, one server's JSON, or a Cursor or VS Code install link")

// pasted is every MCP server in text a person pasted: a settings file or part of one, one server,
// or an install link. SSE servers are left out, as from agents' settings.
func pasted(text string) ([]*inabav1.ImportableMcpServer, error) {
	text = strings.TrimSpace(text)
	var name string
	var raw []byte
	u, err := url.Parse(text)
	web := err == nil && u.Scheme == "https"
	// The app's link, or the one a README's Add to Cursor badge opens (cursor.com/…/install-mcp).
	if err == nil && (u.Scheme == "cursor" && strings.HasSuffix(u.Path, "/mcp/install") || web && strings.HasSuffix(u.Path, "/install-mcp")) {
		// url.Query reads a base64 + as a space.
		config := strings.ReplaceAll(u.Query().Get("config"), " ", "+")
		config = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(config, "="))
		if raw, err = base64.RawStdEncoding.DecodeString(config); err != nil {
			return nil, errPasted
		}
		name = u.Query().Get("name")
	} else if web && strings.HasSuffix(u.Path, "/redirect/mcp/install") {
		// A README's Install in VS Code badge ((insiders.)vscode.dev): the server is in config, its name beside it.
		raw, name = []byte(u.Query().Get("config")), u.Query().Get("name")
	} else if err == nil && (u.Scheme == "vscode" || u.Scheme == "vscode-insiders") && u.Opaque == "mcp/install" {
		// PathUnescape, not QueryUnescape: a + left unencoded in the JSON (g++) is a +.
		s, err := url.PathUnescape(u.RawQuery)
		if err != nil {
			return nil, errPasted
		}
		raw = []byte(s)
	} else {
		raw = []byte(text)
	}

	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		// A snippet cut from a file: "jira": {...}.
		if json.Unmarshal([]byte("{"+string(raw)+"}"), &doc) != nil {
			return nil, errPasted
		}
	}
	var mcp struct {
		Servers json.RawMessage `json:"servers"`
	}
	_ = json.Unmarshal(doc["mcp"], &mcp)
	servers := map[string]foreign{}
	var list json.RawMessage
	for _, l := range []json.RawMessage{doc["mcpServers"], doc["servers"], mcp.Servers, doc["context_servers"]} {
		if list == nil {
			list = l
		}
	}
	switch {
	case list != nil:
		doc = nil
		_ = json.Unmarshal(list, &doc)
	case doc["command"] != nil || doc["url"] != nil || doc["serverUrl"] != nil || doc["httpUrl"] != nil:
		var f struct {
			foreign
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &f) != nil {
			return nil, errPasted
		}
		host := ""
		if u, err := url.Parse(cmp.Or(f.HTTPURL, f.ServerURL, f.URL)); err == nil {
			host = u.Hostname()
		}
		servers[cmp.Or(name, f.Name, host, path.Base(strings.ReplaceAll(f.Command, `\`, "/")))] = f.foreign
		doc = nil
	}
	// Otherwise the text is the servers by name itself. One entry that is not a server is left out.
	for n, v := range doc {
		var f foreign
		if json.Unmarshal(v, &f) == nil {
			servers[n] = f
		}
	}
	if len(servers) == 0 {
		return nil, errPasted
	}
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	slices.Sort(names)
	var out []*inabav1.ImportableMcpServer
	for _, n := range names {
		// shortcut: a url is taken as Streamable HTTP, though Gemini's means SSE; text alone does not say whose it is.
		if m := servers[n].server(n, false); m != nil {
			out = append(out, &inabav1.ImportableMcpServer{Sources: []string{pastedSource}, Server: m})
		}
	}
	return out, nil
}
