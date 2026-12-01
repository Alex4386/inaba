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
		{MaxImageBytes, "image/png", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
		{MaxImageBytes + 1, "image/png", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_IMAGE_TOO_LARGE},
		// Anything that is not an image is a file, with the file's cap.
		{MaxImageBytes + 1, "text/plain", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
		{MaxFileBytes + 1, "", 0, 0, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_FILE_TOO_LARGE},
		{6 << 20, "text/plain", 1, 15 << 20, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_TOTAL_TOO_LARGE},
		{5 << 20, "text/plain", 1, 15 << 20, inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED},
	} {
		if got := AttachmentProblem(c.size, c.mime, c.heldCount, c.heldBytes); got != c.want {
			t.Errorf("AttachmentProblem(%d, %q, %d, %d) = %v, want %v", c.size, c.mime, c.heldCount, c.heldBytes, got, c.want)
		}
	}
}
