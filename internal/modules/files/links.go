package files

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

const (
	// The most distinct paths FindFileLinks looks up in one request.
	maxLinkedPaths = 50
	// Past this many bytes of texts in one request, FindFileLinks finds none.
	maxLinkedMarkdown = 256 << 10
	// In a text longer than this, FindFileLinks finds none: parsing some Markdown takes time that grows as its
	// length squared, a second at this length on a slow machine (CI's), and four at twice it.
	maxLinkedText = 16 << 10
	maxPathBytes  = 1024
	// The scheme of the links FindFileLinks writes, before the link's index.
	linkScheme = "inaba-file:"
)

// parsing is held while FindFileLinks parses, so texts made to be slow to parse take one core of the host, not all.
var parsing = make(chan struct{}, 1)

// GFM, with its web addresses found, so the paths in them are left alone.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

var (
	// path:12 or path:12:3, a line in a file as compilers and agents write it.
	lineSuffix = regexp.MustCompile(`:(\d+)(?::\d+)?$`)
	fileExt    = regexp.MustCompile(`\.[A-Za-z0-9]{1,10}$`)
	namedFile  = regexp.MustCompile(`[A-Za-z][^.]*\.[A-Za-z0-9]*[A-Za-z][A-Za-z0-9]*$`)
	drive      = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	scheme     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	// #L12, or #L12-L20, a line of a file in a link's address.
	lineFragment = regexp.MustCompile(`^L(\d+)`)
)

func splitLineSuffix(path string) (string, uint32) {
	if m := lineSuffix.FindStringSubmatchIndex(path); m != nil && m[0] > 0 {
		if line, err := strconv.ParseUint(path[m[2]:m[3]], 10, 32); err == nil && line > 0 {
			return path[:m[0]], uint32(line)
		}
	}
	return path, 0
}

// pathLike is whether a word, its line taken off, reads as a path: a full one, one from home or from here,
// one through folders to a file with an extension, or a file's name alone (only one that exists becomes a link).
func pathLike(p string, code, line bool) bool {
	if p == "" || len(p) > maxPathBytes || strings.Contains(p, "://") || strings.ContainsAny(p, "*?{}$") ||
		strings.HasPrefix(p, "//") || strings.HasPrefix(p, `\\`) {
		return false
	}
	ext := fileExt.MatchString(filepath.Base(filepath.FromSlash(p)))
	switch {
	case strings.HasPrefix(p, "/"):
		return ext || strings.Contains(p[1:], "/")
	case strings.HasPrefix(p, "~/"), strings.HasPrefix(p, "./"), strings.HasPrefix(p, "../"), drive.MatchString(p):
		return true
	case strings.ContainsAny(p, `/\`):
		return ext
	}
	// A name alone in plain words: one with a letter before and in its extension, so 1.2.3 and 3.14 are not looked up.
	return ext && (code || line || namedFile.MatchString(p))
}

// candidate is a word of an answer that may name a file, or the address of a link the agent wrote, and where
// it is in the Markdown.
type candidate struct {
	start, stop int
	path        string
	line        uint32
	code        bool
	written     bool
}

// writtenPath is the path on the host a link's address names, as agents write them (file:///x, /x, ~/x, C:\x,
// docs/plan.md), and the line of a #L<n>; "" for a web or mail address, a #fragment alone, or another machine's.
func writtenPath(dest string) (string, uint32) {
	dest = string(util.UnescapePunctuations([]byte(dest)))
	var line uint32
	if i := strings.IndexByte(dest, '#'); i >= 0 {
		if m := lineFragment.FindStringSubmatch(dest[i+1:]); m != nil {
			if n, err := strconv.ParseUint(m[1], 10, 32); err == nil {
				line = uint32(n)
			}
		}
		dest = dest[:i]
	}
	switch {
	case drive.MatchString(dest):
		// A Windows drive, not a scheme.
	case len(dest) >= 7 && strings.EqualFold(dest[:7], "file://") && drive.MatchString(dest[7:]):
		// file://C:/x, as agents write it on Windows: the drive is where a URL's host would be.
		dest = dest[7:]
	case len(dest) >= 5 && strings.EqualFold(dest[:5], "file:"):
		u, err := url.Parse(dest)
		if err != nil || u.Host != "" && u.Host != "localhost" {
			return "", 0
		}
		dest = u.Path
		// file:///C:/x is C:/x.
		if len(dest) > 1 && drive.MatchString(dest[1:]) {
			dest = dest[1:]
		}
		return dest, line
	case strings.HasPrefix(dest, "//"):
		return "", 0
	case scheme.MatchString(dest):
		// A bare filename followed by a line number can also look like a URI scheme.
		if name, suffix := splitLineSuffix(dest); suffix == 0 || scheme.MatchString(name) || !pathLike(name, false, true) {
			return "", 0
		}
	default:
		dest, _, _ = strings.Cut(dest, "?")
	}
	if d, err := url.PathUnescape(dest); err == nil {
		dest = d
	}
	return dest, line
}

// candidates finds the words that read as paths in an answer's text and code spans, never in code blocks, web
// addresses, pictures or HTML; and the addresses of the links the agent wrote that may name files.
func candidates(source []byte) []candidate {
	var found []candidate
	add := func(start, stop int, word string, code bool) {
		word, line := splitLineSuffix(word)
		if pathLike(word, code, line > 0) {
			found = append(found, candidate{start, stop, word, line, code, false})
		}
	}
	// Text a parser split, as at _ or *, is put back together where it runs on in the source.
	runStart, runStop := -1, -1
	flush := func() {
		if runStart < 0 {
			return
		}
		words(source, runStart, runStop, func(start, stop int) { add(start, stop, string(source[start:stop]), false) })
		runStart, runStop = -1, -1
	}
	doc := markdown.Parser().Parse(text.NewReader(source))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			flush()
			// The address is where the source has it; a reference's is the definition's, used by others too.
			d := n.Destination
			if n.Reference == nil && len(d) > 0 && len(d) <= maxPathBytes && cap(d) <= cap(source) {
				at := cap(source) - cap(d)
				if at+len(d) <= len(source) && &source[at] == &d[0] {
					if p, line := writtenPath(string(d)); p != "" {
						found = append(found, candidate{at, at + len(d), p, line, false, true})
					}
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Image, *ast.AutoLink, *ast.RawHTML, *ast.HTMLBlock, *ast.CodeBlock, *ast.FencedCodeBlock:
			flush()
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			flush()
			if t, ok := n.FirstChild().(*ast.Text); ok && n.FirstChild() == n.LastChild() {
				word := strings.TrimSpace(string(t.Segment.Value(source)))
				start, stop := t.Segment.Start, t.Segment.Stop
				for start > 0 && source[start-1] == ' ' {
					start--
				}
				for start > 0 && source[start-1] == '`' {
					start--
				}
				for stop < len(source) && source[stop] == ' ' {
					stop++
				}
				for stop < len(source) && source[stop] == '`' {
					stop++
				}
				if !strings.ContainsFunc(word, unicode.IsSpace) {
					add(start, stop, word, true)
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if runStop != n.Segment.Start {
				flush()
				runStart = n.Segment.Start
			}
			runStop = n.Segment.Stop
		}
		return ast.WalkContinue, nil
	})
	flush()
	return found
}

// words calls each with where each word of source[start:stop] is, cut at spaces, without the brackets,
// quotes and punctuation around it.
func words(source []byte, start, stop int, each func(start, stop int)) {
	s := string(source[start:stop])
	// Punctuation past ASCII parts words too: Korean, Japanese and Chinese run a path on into 「」, （）, 。 and 、.
	apart := func(r rune) bool { return unicode.IsSpace(r) || r >= utf8.RuneSelf && unicode.IsPunct(r) }
	for i := 0; i < len(s); {
		j := strings.IndexFunc(s[i:], apart)
		if j < 0 {
			j = len(s)
		} else {
			j += i
		}
		if j == i {
			_, n := utf8.DecodeRuneInString(s[i:])
			i += n
			continue
		}
		a, b := i, j
		for a < b && strings.IndexByte(`(["'<`, s[a]) >= 0 {
			a++
		}
		for b > a && strings.IndexByte(`)]"'>,;.!?:`, s[b-1]) >= 0 {
			b--
		}
		if a < b {
			each(start+a, start+b)
		}
		i = j
	}
}

func (s *service) FindFileLinks(ctx context.Context, req *inabav1.FindFileLinksRequest) (*inabav1.FindFileLinksResponse, error) {
	res := &inabav1.FindFileLinksResponse{Texts: make([]*inabav1.FindFileLinksResponse_Text, len(req.Texts))}
	total := 0
	for i := range res.Texts {
		res.Texts[i] = &inabav1.FindFileLinksResponse_Text{}
		total += len(req.Texts[i])
	}
	if total > maxLinkedMarkdown {
		return res, nil
	}
	ref := &inabav1.ReadFileRequest{ThreadId: req.ThreadId}
	root, err := s.folder(ref)
	if err != nil {
		return nil, err
	}
	select {
	case parsing <- struct{}{}:
		defer func() { <-parsing }()
	case <-ctx.Done():
		return nil, connect.NewError(connect.CodeCanceled, "the request ended before it was read")
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	// Each distinct path is looked up once; nil is one that names nothing to link.
	named := map[string]*inabav1.FindFileLinksResponse_Link{}
	lookup := func(path string) *inabav1.FindFileLinksResponse_Link {
		n, seen := named[path]
		if !seen && len(named) < maxLinkedPaths {
			n = s.lookup(ref, root, realRoot, path)
			named[path] = n
		}
		return n
	}
	for i, text := range req.Texts {
		if len(text) > maxLinkedText || ctx.Err() != nil {
			continue
		}
		source := []byte(text)
		at, at16 := 0, 0
		var markdown strings.Builder
		done := 0
		for _, c := range candidates(source) {
			n, line := lookup(c.path), c.line
			// A written destination may name a file with a literal colon in its name.
			if n == nil && c.written && line == 0 {
				if name, suffix := splitLineSuffix(c.path); suffix > 0 {
					n, line = lookup(name), suffix
				}
			}
			if n == nil || c.start < done {
				continue
			}
			// Candidates come in the order of the text, so its UTF-16 places are counted on as they go.
			if c.start < at {
				at, at16 = 0, 0
			}
			at16 += utf16Len(text[at:c.start])
			end16 := at16 + utf16Len(text[c.start:c.stop])
			at = c.start
			// The Markdown made here: a bare path's words become a link's, a written link's address this one.
			href := linkScheme + strconv.Itoa(len(res.Texts[i].Links))
			markdown.WriteString(text[done:c.start])
			if words := text[c.start:c.stop]; c.written {
				markdown.WriteString(href)
			} else {
				markdown.WriteString("[" + linkWords(words, c.code) + "](" + href + ")")
			}
			done = c.stop
			res.Texts[i].Links = append(res.Texts[i].Links, &inabav1.FindFileLinksResponse_Link{
				Start: uint32(at16), End: uint32(end16), Path: n.Path, Line: line, Folder: n.Folder, Outside: n.Outside,
			})
		}
		if len(res.Texts[i].Links) > 0 {
			res.Texts[i].Markdown = markdown.String() + text[done:]
		}
	}
	return res, nil
}

// linkWords is a bare path's words as a link's: its brackets escaped, but in a code span, whose they are; and a
// last backslash too, which would escape the link's ].
func linkWords(words string, code bool) string {
	if code {
		return words
	}
	var b strings.Builder
	for i := 0; i < len(words); i++ {
		c := words[i]
		switch {
		case c == '\\' && i+1 < len(words) && util.IsPunct(words[i+1]):
			b.WriteString(words[i : i+2])
			i++
		case c == '\\' && i+1 == len(words), c == '[', c == ']':
			b.WriteString("\\" + string(c))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// lookup is what path names, relative to the thread's folder or in full outside it, or nil when it names
// nothing that may be opened: a folder is opened only in the thread's folder, and never the folder itself.
func (s *service) lookup(ref folderRef, root, realRoot, path string) *inabav1.FindFileLinksResponse_Link {
	// While outside is off, a full path not in the folder is never looked at: it may be on another machine, as
	// /net/x/a.go, which looking at reaches.
	if filepath.IsAbs(path) && !s.outside.Load() && !local(root, path) && !local(realRoot, path) {
		return nil
	}
	real, outside, err := s.readable(ref, path)
	if err != nil || outside && !s.outside.Load() {
		return nil
	}
	info, err := os.Stat(real)
	if err != nil || outside && info.IsDir() {
		return nil
	}
	if !outside {
		if real, err = filepath.Rel(realRoot, real); err != nil {
			return nil
		}
	}
	if real == "." {
		return nil
	}
	return &inabav1.FindFileLinksResponse_Link{Path: filepath.ToSlash(real), Folder: info.IsDir(), Outside: outside}
}

// local is whether path is in the folder root, by their names alone.
func local(root, path string) bool {
	r, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(r)
}
