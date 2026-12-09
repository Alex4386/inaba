package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/Alex4386/inaba/internal/proc"
)

// GateCommand is the inaba CLI's command that runs RunGate.
const GateCommand = "browser-mcp"

// Gate is the command that runs the agent's Playwright MCP behind RunGate, the inaba CLI's own
// GateCommand, to which what RunGate needs is added. Empty gives agents Playwright MCP as it is,
// whose tools then say nothing of the person who has the browser.
var Gate []string

// What the agent reads from a tool called while a person has the browser, and before the error of
// one the person took the browser under.
const (
	takenMessage = "The user has taken the browser and has not given it back yet. Nothing was done. " +
		"Ask the user to give control back if you need the browser."
	takenLateMessage = "The user took the browser while this tool was running, and it was stopped: it may have acted in part. " +
		"Look at the page again once you have the browser back, before doing it again. " +
		"Ask the user to give control back if you need the browser."
)

// RunGate runs command, an MCP server on stdio, as this process's own, on in and out: every message
// passes both ways as it is, but for a person who has the browser, which control (an address of the
// DevTools proxy) says. A tool called then is answered here and never reaches the server: refused any
// later, a DevTools command at a time, it leaves Playwright with half of what it began. And a tool
// that fails then, as one running when the person took the browser does once the proxy has dropped
// what it waited with, says so before its own error. It returns once the server has ended.
func RunGate(ctx context.Context, control string, command []string, in io.Reader, out io.Writer) error {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Stderr = os.Stderr
	to, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	from, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	// A group of its own, so ending it also reaches the server a launcher such as npx started.
	group, err := proc.Start(cmd)
	if err != nil {
		return err
	}
	defer group.Release()
	taken := func() bool {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, control, nil)
		if err != nil {
			return false
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 16))
		return string(b) == controlUser
	}
	// Both ways write to out.
	var mu sync.Mutex
	write := func(line []byte) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = out.Write(line)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		r := bufio.NewReader(from)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				// Only a tool's error is read; the rest, screenshots among them, pass as they are.
				if bytes.Contains(line, []byte(`"isError":true`)) && taken() {
					line = withReason(line)
				}
				write(line)
			}
			if err != nil {
				return
			}
		}
	}()
	hungUp := make(chan struct{})
	go func() {
		defer close(hungUp)
		r := bufio.NewReader(in)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				var msg struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
				}
				_ = json.Unmarshal(line, &msg)
				if msg.Method == "tools/call" && len(msg.ID) > 0 && taken() {
					write(toolError(msg.ID, takenMessage))
				} else {
					if line[len(line)-1] != '\n' {
						line = append(line, '\n')
					}
					if _, err := to.Write(line); err != nil {
						return
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-ended:
		// The server ended by itself: so does this, at once, for the agent to see it gone.
		return cmd.Wait()
	case <-ctx.Done():
	case <-hungUp:
	}
	// The agent hung up: the server is told so, and given a moment to end by itself.
	_ = to.Close()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		group.Kill()
		<-ended
	}
	_ = cmd.Wait()
	return nil
}

// toolError is an MCP tool's answer to the call id, failed with text.
func toolError(id json.RawMessage, text string) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{
		"content": []map[string]string{{"type": "text", "text": text}}, "isError": true}})
	return append(b, '\n')
}

// withReason is a failed tool's answer with takenLateMessage before what it says itself; one that
// is not such an answer after all is returned as it is.
func withReason(line []byte) []byte {
	var msg map[string]json.RawMessage
	var result map[string]json.RawMessage
	var content []json.RawMessage
	var failed bool
	if json.Unmarshal(line, &msg) != nil || json.Unmarshal(msg["result"], &result) != nil ||
		json.Unmarshal(result["isError"], &failed) != nil || !failed || json.Unmarshal(result["content"], &content) != nil {
		return line
	}
	reason, _ := json.Marshal(map[string]string{"type": "text", "text": takenLateMessage})
	result["content"], _ = json.Marshal(append([]json.RawMessage{reason}, content...))
	msg["result"], _ = json.Marshal(result)
	b, err := json.Marshal(msg)
	if err != nil {
		return line
	}
	return append(b, '\n')
}
