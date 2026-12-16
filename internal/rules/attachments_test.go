package rules

import (
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestAttachmentProblem(t *testing.T) {
	for _, c := range []struct {
		size                 int
		mime                 string
		heldCount, heldBytes int
		want                 inabav1.AttachmentProblem
	}{
		{0, "image/png", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_EMPTY},
		{1, "image/png", MaxAttachments, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_TOO_MANY},
		{1, "", MaxAttachments - 1, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
		// Too large to go in the message, an image or a file is uploaded, up to the upload's cap.
		{MaxImageBytes + 1, "image/png", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
		{MaxUploadBytes, "", 0, MaxAttachmentBytes, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
		{MaxUploadBytes + 1, "", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_FILE_TOO_LARGE},
		{MaxUploadBytes + 1, "image/png", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_FILE_TOO_LARGE},
	} {
		if got := AttachmentProblem(c.size, c.mime, c.heldCount, c.heldBytes); got != c.want {
			t.Errorf("AttachmentProblem(%d, %q, %d, %d) = %v, want %v", c.size, c.mime, c.heldCount, c.heldBytes, got, c.want)
		}
	}
}

func TestInline(t *testing.T) {
	for _, c := range []struct {
		size, held int
		mime       string
		want       bool
	}{
		{MaxImageBytes, 0, "image/png", true},
		{MaxImageBytes + 1, 0, "image/png", false},
		// A file is never shown to the agent as an image.
		{1, 0, "text/plain", false},
		{MaxImageBytes, MaxAttachmentBytes - MaxImageBytes, "image/png", true},
		{MaxImageBytes, MaxAttachmentBytes - MaxImageBytes + 1, "image/png", false},
	} {
		if got := Inline(c.size, c.mime, c.held); got != c.want {
			t.Errorf("Inline(%d, %q, %d) = %v, want %v", c.size, c.mime, c.held, got, c.want)
		}
	}
}
