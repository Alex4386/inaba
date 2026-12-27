package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// linked is the texts as FindFileLinks made their Markdown, with each inaba-file:<n> written as what link n
// names: path#L<line>, ?dir after a folder's and ?out after one outside the thread's folder. Each link's UTF-16
// place in its text is checked to be what the Markdown links.
func linked(t *testing.T, s *service, id string, texts ...string) []string {
	t.Helper()
	res, err := s.FindFileLinks(rpc.Trusted(context.Background()), &inabav1.FindFileLinksRequest{ThreadId: id, Texts: texts})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Texts) != len(texts) {
		t.Fatalf("%d texts for %d", len(res.Texts), len(texts))
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		md := res.Texts[i].Markdown
		if md == "" {
			md = text
		}
		u := utf16.Encode([]rune(text))
		for n, l := range slices.Backward(res.Texts[i].Links) {
			shown := string(utf16.Decode(u[l.Start:l.End]))
			before := string(utf16.Decode(u[:l.Start]))
			// A bare path's words are the link's; a written link's address follows its ( or <.
			if !strings.Contains(md, "["+linkWords(shown, strings.HasPrefix(shown, "`"))+"](") && !strings.HasSuffix(before, "(") && !strings.HasSuffix(before, "<") {
				t.Errorf("%q: link %d at %q", text, n, shown)
			}
			href := l.Path
			if l.Line > 0 {
				href += fmt.Sprintf("#L%d", l.Line)
			}
			if l.Folder {
				href += "?dir"
			}
			if l.Outside {
				href += "?out"
			}
			md = strings.Replace(md, fmt.Sprintf("%s%d", linkScheme, n), href, 1)
		}
		out[i] = md
	}
	return out
}

func TestFindFileLinks(t *testing.T) {
	s, id, dir, outside := outsideThread(t)
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "my file(1).go"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "src", "b.ts"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "src", "[id]%(1).ts"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(outside, "shot.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(outside, "shot.txt"), filepath.Join(dir, "out.txt"))
	realOutside, _ := filepath.EvalSymlinks(outside)
	shot := filepath.ToSlash(filepath.Join(realOutside, "shot.txt"))
	link := func(md string) string {
		t.Helper()
		return linked(t, s, id, md)[0]
	}
	same := []string{
		"```\nsrc/b.ts\n```",
		"    src/b.ts",
		"[src/b.ts](x) and [a](https://example.com/a.go) [b](mailto:a@b.c) [c](#L3) [d](//server/share/a.go) [e](file://server/share/a.go)",
		"[ref][r]\n\n[r]: src/b.ts",
		"![src/b.ts](src/b.ts)",
		"https://example.com/src/b.ts and www.example.com/src/b.ts",
		"<div>\nsrc/b.ts\n</div>",
		"src/missing.ts and `nope.go`",
		"b.ts alone, without a line",
		"src and and/or",
		"`" + filepath.Join(outside, "shot.txt") + "`, out.txt:2, ~/x.txt", // outside, while off
		"[x](" + filepath.ToSlash(filepath.Join(outside, "shot.txt")) + ") [y](../x) [z](.)",
	}
	for _, md := range same {
		if got := link(md); got != md {
			t.Errorf("%q became %q", md, got)
		}
	}
	for md, want := range map[string]string{
		"See `src/b.ts`.":                       "See [`src/b.ts`](src/b.ts).",
		"Edit src/b.ts, then (./a.go).":         "Edit [src/b.ts](src/b.ts), then ([./a.go](a.go)).",
		"Line a.go:12 or src/b.ts:3:9":          "Line [a.go:12](a.go#L12) or [src/b.ts:3:9](src/b.ts#L3)",
		"`./src` is here":                       "[`./src`](src?dir) is here",
		"한글 😀 src/b.ts and `a.go`":              "한글 😀 [src/b.ts](src/b.ts) and [`a.go`](a.go)",
		"| f |\n|---|\n| src/b.ts |":            "| f |\n|---|\n| [src/b.ts](src/b.ts) |",
		"In _src/b.ts_":                         "In _[src/b.ts](src/b.ts)_",
		"`src/[id]%(1).ts` and src/[id]%(1).ts": "[`src/[id]%(1).ts`](src/[id]%(1).ts) and [src/\\[id\\]%(1).ts](src/[id]%(1).ts)",
		"「src/b.ts」を見て。src/b.ts、（src/b.ts）":     "「[src/b.ts](src/b.ts)」を見て。[src/b.ts](src/b.ts)、（[src/b.ts](src/b.ts)）",
		"src/b.ts。":                             "[src/b.ts](src/b.ts)。",
		// Links the agent wrote, by their address.
		"[see](src/b.ts) [b](<src/b.ts#L4>) [c](./src/my%20file(1).go) [d](src/)":                       "[see](src/b.ts) [b](<src/b.ts#L4>) [c](src/my file(1).go) [d](src?dir)",
		"[e](file://" + filepath.ToSlash(dir) + "/a.go#L3) [f](" + filepath.ToSlash(dir) + "/src/b.ts)": "[e](a.go#L3) [f](src/b.ts)",
		"[a](" + filepath.ToSlash(dir) + "/src/b.ts:87) [b](src/b.ts:3:9) [c](a.go:12)":                 "[a](src/b.ts#L87) [b](src/b.ts#L3) [c](a.go#L12)",
		"[a](file://" + filepath.ToSlash(dir) + "/src/my%20file(1).go:4)":                               "[a](src/my file(1).go#L4)",
		"`src/my file(1).go`":                   "`src/my file(1).go`", // spaces: not a path to guess at
		filepath.Join(dir, "a.go") + " in full": "[" + filepath.Join(dir, "a.go") + "](a.go) in full",
	} {
		if got := link(md); got != want {
			t.Errorf("%q became %q, not %q", md, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(dir, "src", "b.ts:87"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if md := "[a](src/b.ts:87)"; link(md) != md {
			t.Fatal("a literal filename with a colon lost its suffix")
		}
	}

	// On: files outside the folder too, by their full path, as a link in the folder leads.
	s.outside.Store(true)
	md := "`" + filepath.Join(outside, "shot.txt") + "` and out.txt:2 and " + outside + "/box and [x](" + filepath.ToSlash(filepath.Join(outside, "shot.txt")) + "#L5)"
	got := link(md)
	want := "[`" + filepath.Join(outside, "shot.txt") + "`](" + shot + "?out) and [out.txt:2](" + shot + "#L2?out) and " + outside + "/box and [x](" + shot + "#L5?out)"
	if got != want {
		t.Errorf("on: %q became %q, not %q", md, got, want)
	}
	if got := link("`src/b.ts`"); got != "[`src/b.ts`](src/b.ts)" {
		t.Errorf("on, inside: %q", got)
	}
}

func TestFindFileLinksTexts(t *testing.T) {
	s, id, _, _ := outsideThread(t)
	got := linked(t, s, id, "`a.go`", "", "nothing", "`a.go` again")
	if want := []string{"[`a.go`](a.go)", "", "nothing", "[`a.go`](a.go) again"}; !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
}

func TestFindFileLinksCaps(t *testing.T) {
	s, id, dir, _ := outsideThread(t)
	var md strings.Builder
	for i := range maxLinkedPaths + 10 {
		name := fmt.Sprintf("f%02d.go", i)
		os.WriteFile(filepath.Join(dir, name), nil, 0o644)
		fmt.Fprintf(&md, "`%s` ", name)
	}
	got := linked(t, s, id, md.String())
	if n := strings.Count(got[0], "]("); n != maxLinkedPaths {
		t.Fatalf("%d linked of %d", n, maxLinkedPaths+10)
	}
	// Over the cap in all, across the texts.
	big := []string{"`a.go`", strings.Repeat("x", maxLinkedMarkdown)}
	if got := linked(t, s, id, big...); !slices.Equal(got, big) {
		t.Fatalf("over the cap: %q", got[0])
	}
	// A text over its own cap, beside one under it.
	long := []string{"`a.go`", "`a.go`" + strings.Repeat("x", maxLinkedText)}
	if got := linked(t, s, id, long...); got[0] != "[`a.go`](a.go)" || got[1] != long[1] {
		t.Fatalf("over a text's cap: %q", got)
	}
}

// Some Markdown takes a parser time that grows as its length squared; a text at the cap is still read quickly.
func TestFindFileLinksSlowMarkdown(t *testing.T) {
	s, id, _, _ := outsideThread(t)
	for _, md := range []string{strings.Repeat("[a](", maxLinkedText/4), strings.Repeat(">", maxLinkedText), strings.Repeat("![a](", maxLinkedText/5)} {
		start := time.Now()
		linked(t, s, id, md)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.10q… took %v", md, d)
		}
	}
}

func TestPathLike(t *testing.T) {
	for p, want := range map[string]bool{
		"/etc/hosts": true, "/a.go": true, "/usr": false, "~/x": true, "./x": true, "../x": true,
		`C:\x\y.go`: true, "C:/x": true, `\\server\share\a.go`: false, "//host/a.go": false,
		"src/a.go": true, `src\a.go`: true, "and/or": false, "a.go": true, "evil.svg": true, "e.g.": false, "1.2.3": false, "3.14": false, "v1.2": false,
		"http://x/a.go": false, "src/*.go": false, "$HOME/a.go": false, "/" + strings.Repeat("a", 1100): false,
	} {
		if got := pathLike(p, false, false); got != want {
			t.Errorf("pathLike(%q) = %v", p, got)
		}
	}
	if !pathLike("a.go", true, false) || !pathLike("a.go", false, true) {
		t.Error("a name alone, in code or with a line")
	}
}

func TestWrittenPathWindowsDrives(t *testing.T) {
	for dest, want := range map[string]string{"file://C:/Users/a.go#L3": "C:/Users/a.go", "file:///C:/a.go": "C:/a.go", `C:\a.go`: `C:\a.go`, "file://host/a.go": ""} {
		if got, _ := writtenPath(dest); got != want {
			t.Errorf("%q is %q, not %q", dest, got, want)
		}
	}
}
