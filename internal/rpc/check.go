package rpc

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
)

// MaxName is the most characters a name has: a host's, a project's, an account's display
// name or a passkey's. The web app's maxName is the same number.
const MaxName = 64

// LongName reports whether a name has more than MaxName characters. Characters, not
// bytes: a Korean name is three bytes a character, and the web counts characters.
func LongName(name string) bool { return utf8.RuneCountInString(name) > MaxName }

// Picture checks a picture sent as a data: URL of a PNG, JPEG or WebP image, or an SVG
// one too if svg, of at most max bytes, and returns its type and bytes. what names it in
// the error, such as "a picture".
func Picture(what, dataURL string, max int, svg bool) (contentType string, data []byte, err error) {
	head, payload, ok := strings.Cut(dataURL, ";base64,")
	contentType = strings.TrimPrefix(head, "data:")
	data, err = base64.StdEncoding.DecodeString(payload)
	kinds := "PNG, JPEG or WebP"
	if svg {
		kinds = "PNG, JPEG, WebP or SVG"
	}
	switch contentType {
	case "image/png", "image/jpeg", "image/webp":
	case "image/svg+xml":
		ok = ok && svg
	default:
		ok = false
	}
	if !ok || !strings.HasPrefix(head, "data:") || err != nil || len(data) == 0 || len(data) > max {
		return "", nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("%s is a %s image of at most %d KiB, as a data: URL", what, kinds, max>>10))
	}
	return contentType, data, nil
}
