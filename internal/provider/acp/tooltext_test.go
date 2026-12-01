package acp

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	sdk "github.com/coder/acp-go-sdk"
)

func TestToolText(t *testing.T) {
	for raw, want := range map[string]string{
		`{"command":"ls -la"}`:         "ls -la",
		`{"command":["git","status"]}`: "git status",
		`{"path":"a.go"}`:              "{\n  \"path\": \"a.go\"\n}",
		`null`:                         "",
		`{}`:                           "",
	} {
		if got := toolInput(json.RawMessage(raw)); got != want {
			t.Errorf("input %s: %q", raw, got)
		}
	}
	text := sdk.ToolCallContent{Content: &sdk.ToolCallContentContent{Content: sdk.TextBlock("a.txt\nb.txt")}}
	if got, _ := toolOutput([]sdk.ToolCallContent{text}, json.RawMessage(`"ignored"`)); got != "a.txt\nb.txt" {
		t.Errorf("content: %q", got)
	}
	if got, _ := toolOutput(nil, json.RawMessage(`"`+"```console\\nNOTES.md\\nmain.go\\n```"+`"`)); got != "NOTES.md\nmain.go" {
		t.Errorf("fenced: %q", got)
	}
	if got, _ := toolOutput(nil, json.RawMessage(`"plain"`)); got != "plain" {
		t.Errorf("raw string: %q", got)
	}
	// A long output is cut on a character boundary.
	long := clip(strings.Repeat("가", maxToolOutput))
	if len(long) > maxToolOutput+5 || !utf8.ValidString(long) || !strings.HasSuffix(long, "…") {
		t.Errorf("clipped to %d bytes, valid %v", len(long), utf8.ValidString(long))
	}
}

// Images a tool gives back show as images: out of its text, and out of the log when bad or too big.
func TestToolImages(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nnot really")
	b64 := base64.StdEncoding.EncodeToString(png)
	block := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + b64 + `"}}`

	// From the ACP content, beside its text; the raw copy of the same image is not added again.
	content := []sdk.ToolCallContent{
		{Content: &sdk.ToolCallContentContent{Content: sdk.TextBlock("a picture")}},
		{Content: &sdk.ToolCallContentContent{Content: sdk.ImageBlock(b64, "image/png")}},
	}
	out, images := toolOutput(content, json.RawMessage("["+block+"]"))
	if out != "a picture" || len(images) != 1 || string(images[0].Data) != string(png) || images[0].MimeType != "image/png" {
		t.Fatalf("content: %q, %v", out, images)
	}

	// From raw output as Claude's API writes it, alone or listed with text: no base64 left in the text.
	for raw, want := range map[string]string{
		"[" + block + "]": "",
		block:             "",
		`[{"type":"text","text":"seen"},` + block + `]`: "seen",
	} {
		out, images := toolOutput(nil, json.RawMessage(raw))
		if out != want || len(images) != 1 || string(images[0].Data) != string(png) {
			t.Errorf("raw %.40s: %q, %d images", raw, out, len(images))
		}
	}

	// Bad base64, a type that is no image, and an image over the cap are left out.
	big := base64.StdEncoding.EncodeToString(make([]byte, 6<<20))
	for _, c := range []sdk.ContentBlock{sdk.ImageBlock("not base64!", "image/png"), sdk.ImageBlock(b64, "text/plain"), sdk.ImageBlock(big, "image/png")} {
		if _, images := toolOutput([]sdk.ToolCallContent{{Content: &sdk.ToolCallContentContent{Content: c}}}, nil); len(images) != 0 {
			t.Errorf("kept %d bytes of %s", len(images[0].Data), images[0].MimeType)
		}
	}

	// Other JSON is still shown as JSON.
	if out, images := toolOutput(nil, json.RawMessage(`{"stdout":"x"}`)); out != "{\n  \"stdout\": \"x\"\n}" || images != nil {
		t.Errorf("json: %q, %v", out, images)
	}
	// So is an image by URL, rather than being lost.
	if out, _ := toolOutput(nil, json.RawMessage(`[{"type":"image","source":{"type":"url","url":"https://x/a.png"}}]`)); !strings.Contains(out, "https://x/a.png") {
		t.Errorf("url: %q", out)
	}
}
