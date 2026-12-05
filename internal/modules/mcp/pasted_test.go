package mcp

import (
	"encoding/base64"
	"net/url"
	"slices"
	"testing"
)

func TestServersAreReadFromPastedText(t *testing.T) {
	for _, c := range []struct {
		form, text string
		// Each server found as name, then its command or address.
		want []string
	}{
		{"Claude's file", `{"mcpServers": {"fs": {"command": "npx", "args": ["-y", "fs"]}, "old": {"type": "sse", "url": "https://sse.example/sse"}}}`, []string{"fs", "npx"}},
		{"VS Code's file", `{"servers": {"gh": {"type": "http", "url": "https://api.githubcopilot.com/mcp/"}}}`, []string{"gh", "https://api.githubcopilot.com/mcp/"}},
		{"VS Code's settings", `{"mcp": {"servers": {"gh": {"type": "streamable-http", "url": "https://gh.example/mcp"}}}}`, []string{"gh", "https://gh.example/mcp"}},
		{"Zed's settings", `{"context_servers": {"z": {"source": "custom", "command": "z-mcp", "args": []}}}`, []string{"z", "z-mcp"}},
		{"Windsurf's file", `{"mcpServers": {"w": {"serverUrl": "https://w.example/mcp"}}}`, []string{"w", "https://w.example/mcp"}},
		{"servers by name", `{"jira": {"url": "https://mcp.atlassian.com/v1/mcp"}, "b": {"command": "b"}}`, []string{"b", "b", "jira", "https://mcp.atlassian.com/v1/mcp"}},
		{"a snippet", ` "jira": {"url": "https://mcp.atlassian.com/v1/mcp"} `, []string{"jira", "https://mcp.atlassian.com/v1/mcp"}},
		{"one server, named", `{"name": "gh", "type": "http", "url": "https://gh.example/mcp"}`, []string{"gh", "https://gh.example/mcp"}},
		{"one server by address", `{"httpUrl": "https://mcp.linear.app/mcp"}`, []string{"mcp.linear.app", "https://mcp.linear.app/mcp"}},
		{"one server by command", `{"command": "/usr/local/bin/pg-mcp"}`, []string{"pg-mcp", "/usr/local/bin/pg-mcp"}},
		{"one SSE server", `{"type": "sse", "url": "https://sse.example/sse"}`, nil},
		{"a Cursor link", "cursor://anysphere.cursor-deeplink/mcp/install?name=postgres&config=eyJjb21tYW5kIjoibnB4IiwiYXJncyI6WyIteSIsIkBtb2RlbGNvbnRleHRwcm90b2NvbC9zZXJ2ZXItcG9zdGdyZXMiLCJwb3N0Z3Jlc3FsOi8vbG9jYWxob3N0L215ZGIiXX0=", []string{"postgres", "npx"}},
		{"a Cursor link, URL-safe and unpadded", "cursor://anysphere.cursor-deeplink/mcp/install?name=linear&config=eyJ1cmwiOiJodHRwczovL21jcC5saW5lYXIuYXBwL21jcCJ9", []string{"linear", "https://mcp.linear.app/mcp"}},
		{"a VS Code link", "vscode:mcp/install?%7B%22name%22%3A%22github%22%2C%22type%22%3A%22http%22%2C%22url%22%3A%22https%3A%2F%2Fapi.githubcopilot.com%2Fmcp%2F%22%7D", []string{"github", "https://api.githubcopilot.com/mcp/"}},
		{"a VS Code Insiders link", `vscode-insiders:mcp/install?{"name":"fs","command":"npx","args":["fs"]}`, []string{"fs", "npx"}},
	} {
		got, err := pasted(c.text)
		if err != nil {
			t.Fatalf("%s: %v", c.form, err)
		}
		var flat []string
		for _, f := range got {
			if !slices.Equal(f.Sources, []string{pastedSource}) || !f.Server.Enabled {
				t.Fatalf("%s: %v", c.form, f)
			}
			flat = append(flat, f.Server.Name, f.Server.Command+f.Server.Url)
		}
		if !slices.Equal(flat, c.want) {
			t.Fatalf("%s: got %v, want %v", c.form, flat, c.want)
		}
	}
	for _, text := range []string{"hello", `{"a": 1}`, "[]", "cursor://anysphere.cursor-deeplink/mcp/install?name=x&config=!!", "vscode:mcp/install?nope"} {
		if _, err := pasted(text); err == nil {
			t.Fatalf("%q read as servers", text)
		}
	}
}

func TestPastedBadgeLinks(t *testing.T) {
	cfg := base64.StdEncoding.EncodeToString([]byte(`{"url":"https://mcp.linear.app/mcp"}`))
	vs := url.QueryEscape(`{"type":"http","url":"https://api.githubcopilot.com/mcp/"}`)
	for link, want := range map[string]string{
		"https://cursor.com/en/install-mcp?name=linear&config=" + url.QueryEscape(cfg): "linear",
		"https://insiders.vscode.dev/redirect/mcp/install?name=github&config=" + vs:    "github",
		`vscode:mcp/install?{"name":"cc","command":"g++"}`:                             "cc",
	} {
		got, err := pasted(link)
		if err != nil || len(got) != 1 || got[0].Server.Name != want {
			t.Fatalf("%s: %v %v", link, got, err)
		}
		if want == "cc" && got[0].Server.Command != "g++" {
			t.Fatalf("+ in an unencoded link: %q", got[0].Server.Command)
		}
	}
}
