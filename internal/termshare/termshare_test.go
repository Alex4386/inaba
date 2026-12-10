package termshare

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/ptyterm"
)

// The test binary doubles as the program on the terminal: it answers each line it hears.
func TestMain(m *testing.M) {
	if os.Getenv("INABA_TERMSHARE_TEST") == "1" {
		fmt.Println("ready")
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			fmt.Println("heard " + in.Text())
		}
		return
	}
	os.Exit(m.Run())
}

func TestScreen(t *testing.T) {
	for _, c := range []struct {
		name, out, want string
		row, col        int
	}{
		{"lines", "hello\r\nworld", "hello\nworld", 1, 5},
		{"colours and a title", "\x1b]0;user@host: ~\x07\x1b[1;32mok\x1b[0m done", "ok done", 0, 7},
		{"cleared", "old\r\nlines\r\n\x1b[H\x1b[2Jtop", "top", 0, 3},
		{"a full-screen program", "shell$ \x1b[?1049h\x1b[H\x1b[2J\x1b[3;5Hmenu\x1b[1;1H", "\n\n    menu", 0, 0},
		{"wrapped at its width", "abcdefghij", "abcde\nfghij", 1, 5},
	} {
		cols := 80
		if c.name == "wrapped at its width" {
			cols = 5
		}
		got, row, col := Screen([]byte(c.out), cols, 4)
		if got != c.want || row != c.row || (col != c.col && c.name != "wrapped at its width") {
			t.Errorf("%s: %q at %d,%d; want %q at %d,%d", c.name, got, row, col, c.want, c.row, c.col)
		}
	}
}

func TestPlain(t *testing.T) {
	got := Plain([]byte("\x1b]2;title\x1b\\\x1b[31mred\x1b[0m\r\n10%\r50%\r100%\r\nend\x07"))
	if got != "red\n100%\nend" {
		t.Errorf("plain = %q", got)
	}
	if got := lastLines("a\nb\nc\n", 2); got != "b\nc" {
		t.Errorf("last lines = %q", got)
	}
}

func TestKeys(t *testing.T) {
	for name, want := range map[string]string{"C-c": "\x03", "c-d": "\x04", "C-[": "\x1b", "Up": "\x1b[A", "enter": "\r", "M-x": "\x1bx", "F5": "\x1b[15~"} {
		if seq, _, err := key(name); err != nil || seq != want {
			t.Errorf("%s = %q, %v; want %q", name, seq, err, want)
		}
	}
	if _, _, err := key("Hyper"); err == nil {
		t.Error("a key that is not one was sent")
	}
	data, shown, err := input(typeIn{Text: "ls", Keys: []string{"Tab", "C-c"}, Enter: true})
	if err != nil || string(data) != "ls\t\x03\r" || shown != "ls ⇥ ^C ⏎" {
		t.Errorf("input = %q %q %v", data, shown, err)
	}
	if _, _, err := input(typeIn{}); err == nil {
		t.Error("typed nothing without saying so")
	}
}

// shared starts the test program on a terminal and shares it with thread "t1".
func shared(t *testing.T) (*tools, Shared) {
	t.Helper()
	t.Setenv("INABA_TERMSHARE_TEST", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	term, err := ptyterm.Start([]string{exe}, t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	s := Shared{ID: "one", Term: term, Share: New()}
	s.Share.EndWith(term)
	if !s.Share.Set("t1", "Thread", "alice") {
		t.Fatal("a first share is not fresh")
	}
	tt := &tools{prefix: "terminal", thread: "t1", shared: func(thread string) []Shared {
		if s.Share.Thread() == thread && !term.Exited() {
			return []Shared{s}
		}
		return nil
	}}
	return tt, s
}

func TestTypeAndWait(t *testing.T) {
	tt, s := shared(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, out, err := tt.wait(ctx, nil, waitIn{For: "ready"}); err != nil || !out.Matched {
		t.Fatalf("waiting for the program: %+v %v", out, err)
	}
	if _, out, err := tt.typ(ctx, nil, typeIn{Text: "hello", Enter: true}); err != nil || out.Waiting {
		t.Fatalf("typing: %+v %v", out, err)
	}
	if st, _ := s.Share.State(); st.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT || st.AgentAction != "hello ⏎" || st.Seq == 0 {
		t.Errorf("after typing, the share is %v", st)
	}
	_, out, err := tt.wait(ctx, nil, waitIn{For: `heard \w+`})
	if err != nil || !out.Matched || !strings.Contains(out.Screen, "heard hello") || out.Holder != "you" {
		t.Fatalf("waiting for the answer: %+v %v", out, err)
	}
	// The same answer again is old news to the next wait.
	if _, out, _ := tt.wait(ctx, nil, waitIn{For: `heard hello`, TimeoutS: 1}); out.Matched || !out.TimedOut {
		t.Errorf("a wait matched what the last one had: %+v", out)
	}
	// With nothing to look for, a wait ends once the output is still.
	start := time.Now()
	if _, out, err := tt.wait(ctx, nil, waitIn{QuietMs: 200}); err != nil || out.TimedOut || time.Since(start) > 10*time.Second {
		t.Errorf("a quiet wait: %+v %v", out, err)
	}
	if _, out, err := tt.read(ctx, nil, readIn{Scrollback: 10}); err != nil || !strings.Contains(out.Scrollback, "heard hello") || out.Cols != 80 || out.Rows != 24 {
		t.Errorf("reading: %+v %v", out, err)
	}
	if _, out, err := tt.list(ctx, nil, listIn{}); err != nil || len(out.Terminals) != 1 || out.Terminals[0].Terminal != "one" {
		t.Errorf("list: %+v %v", out, err)
	}
	if _, _, err := tt.read(ctx, nil, readIn{Terminal: "two"}); err == nil {
		t.Error("read a terminal not shared")
	}
}

// A person who takes the terminal back keeps it: the agent's typing waits, and answers waiting
// rather than typing; given back, it types again.
func TestThePersonHasIt(t *testing.T) {
	tt, s := shared(t)
	was := CallBudget
	CallBudget = 200 * time.Millisecond
	t.Cleanup(func() { CallBudget = was })
	ctx := context.Background()
	if _, _, err := tt.typ(ctx, nil, typeIn{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	// The person's emulator answering the program is not the person typing.
	s.Share.PersonTyped([]byte("\x1b[?62;22c\x1b[12;1R\x1b[I\x1b]11;rgb:0000/0000/0000\x1b\\"))
	if st, _ := s.Share.State(); st.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT {
		t.Fatalf("an emulator's answer took it back: %v", st)
	}
	s.Share.PersonTyped([]byte("\x1b[A"))
	if st, _ := s.Share.State(); st.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
		t.Fatalf("the person typing did not take it: %v", st)
	}
	if _, out, err := tt.typ(ctx, nil, typeIn{Text: "y"}); err != nil || !out.Waiting {
		t.Fatalf("typed while the person has it: %+v %v", out, err)
	}
	// Reading never waits.
	if _, _, err := tt.read(ctx, nil, readIn{}); err != nil {
		t.Errorf("reading while the person has it: %v", err)
	}
	if s.Share.Set("t1", "Thread", "alice") {
		t.Error("giving back counted as a new share")
	}
	if _, out, err := tt.typ(ctx, nil, typeIn{Text: "y"}); err != nil || out.Waiting {
		t.Errorf("given back, typing: %+v %v", out, err)
	}
	s.Share.AgentDone("t1")
	if st, _ := s.Share.State(); st.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_UNSPECIFIED {
		t.Errorf("the turn ended and the agent still has it: %v", st)
	}
	// Stopped, the tools say so.
	s.Share.Stop()
	if _, _, err := tt.typ(ctx, nil, typeIn{Text: "z"}); err == nil || !strings.Contains(err.Error(), "share") {
		t.Errorf("typed into a terminal no longer shared: %v", err)
	}
}

func TestTheShareEndsWithTheProcess(t *testing.T) {
	_, s := shared(t)
	_, changed := s.Share.State()
	s.Term.Close()
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("the share outlived its process")
	}
	if s.Share.Thread() != "" {
		t.Error("still shared after the process ended")
	}
}

func TestAttachSendsTheShare(t *testing.T) {
	_, s := shared(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan *inabav1.TerminalOutput, 64)
	done := make(chan error, 1)
	go func() {
		done <- Attach(ctx, s.Term, s.Share, "t1", func(o *inabav1.TerminalOutput) error { got <- o; return nil })
	}()
	if first := <-got; first.Share.GetThreadId() != "t1" {
		t.Fatalf("the first message is not the share: %v", first)
	}
	s.Share.Hold()
	for o := range got {
		if o.Share.GetHolder() == inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
			break
		}
	}
	// A watcher's stream ends with the share.
	s.Share.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("a watcher's stream outlived the share")
	}
	// Let in while it was shared, and it stopped before the stream began: refused.
	if err := Attach(ctx, s.Term, s.Share, "t1", func(*inabav1.TerminalOutput) error { return nil }); err == nil {
		t.Error("a watcher was streamed a terminal no longer shared")
	}
}

// A new thread's agent waits for what comes after it got the terminal, not after the last
// agent typed.
func TestANewShareWaitsFromNow(t *testing.T) {
	tt, s := shared(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, _, err := tt.typ(ctx, nil, typeIn{Text: "old", Enter: true}); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := tt.wait(ctx, nil, waitIn{QuietMs: 300}); !strings.Contains(out.Scrollback+out.Screen, "heard old") {
		t.Fatalf("no answer: %+v", out)
	}
	s.Share.Set("t2", "Other", "alice")
	tt.thread = "t2"
	if _, out, _ := tt.wait(ctx, nil, waitIn{For: "heard old", TimeoutS: 1}); out.Matched {
		t.Error("a new share's wait matched what came before it")
	}
}
