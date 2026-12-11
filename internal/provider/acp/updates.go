package acp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"

	sdk "github.com/coder/acp-go-sdk"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// updatesOut passes the agent's output on to the SDK, but for its updates, which it hands to onUpdate
// itself, one at a time and in order, before reading on. The SDK would queue them, at most 1024, and
// cut the agent off past that: a long session's replay, read from a file, comes faster than it
// decodes. Here a slow update holds the agent's writing back instead, and every update before an
// answer is handled before the SDK sees the answer, as it would have done.
func (s *session) updatesOut(r io.Reader) *io.PipeReader {
	pr, pw := io.Pipe()
	go func() {
		br := bufio.NewReader(r)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 && !(bytes.Contains(line, suggestionsMark) && s.onSuggestions(line)) && !s.onLine(line) {
				if _, werr := pw.Write(line); werr != nil {
					return
				}
			}
			if err != nil {
				pw.CloseWithError(err)
				return
			}
		}
	}()
	return pr
}

var updateMark = []byte(`"session/update"`)

// The SDK has no type for prompt suggestions yet, so they are read here.
var suggestionsMark = []byte(`"sessionUpdate":"prompt_suggestions_update"`)

// onSuggestions passes on the prompts the agent suggests the person send next, and reports whether
// the line was those.
func (s *session) onSuggestions(line []byte) bool {
	var n struct {
		Method string `json:"method"`
		Params struct {
			Update struct {
				Kind        string `json:"sessionUpdate"`
				Suggestions []struct {
					Prompt []sdk.ContentBlock `json:"prompt"`
				} `json:"suggestions"`
			} `json:"update"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &n) != nil || n.Method != "session/update" || n.Params.Update.Kind != "prompt_suggestions_update" {
		return false
	}
	s.mu.Lock()
	replaying := s.replaying
	s.mu.Unlock()
	// What was suggested once, read back with an old session, is no suggestion now.
	if replaying {
		return true
	}
	ev := &inabav1.PromptSuggestions{}
	for _, sg := range n.Params.Update.Suggestions {
		var text strings.Builder
		for _, b := range sg.Prompt {
			if b.Text != nil {
				text.WriteString(b.Text.Text)
			}
		}
		if t := strings.TrimSpace(text.String()); t != "" {
			ev.Suggestions = append(ev.Suggestions, t)
		}
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PromptSuggestions{PromptSuggestions: ev}})
	return true
}

// onLine handles a line of the agent's that is a session update, in the version the session speaks, and
// reports whether it was one.
func (s *session) onLine(line []byte) bool {
	if s.v2 != nil {
		return s.onLine2(line)
	}
	return s.onUpdateLine(line)
}

// onUpdateLine handles a line of the agent's that is a session update, and reports whether it was one.
// One the SDK does not know is left to it, as before.
func (s *session) onUpdateLine(line []byte) bool {
	if !bytes.Contains(line, updateMark) {
		return false
	}
	var n struct {
		ID     json.RawMessage         `json:"id"`
		Method string                  `json:"method"`
		Params sdk.SessionNotification `json:"params"`
	}
	if json.Unmarshal(line, &n) != nil || n.ID != nil || n.Method != "session/update" || n.Params.Validate() != nil {
		return false
	}
	s.onUpdate(n.Params.Update)
	return true
}
