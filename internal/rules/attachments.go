package rules

import (
	"strings"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The host's caps on a message's files. The apps check them as files are added, through libinaba,
// so a refusal shows before the upload.
const (
	MaxAttachments     = 20
	MaxImageBytes      = 5 << 20
	MaxFileBytes       = 10 << 20
	MaxAttachmentBytes = 20 << 20
)

// IsImage reports whether a file of this type goes to the agent as an image rather than a file.
func IsImage(mimeType string) bool { return strings.HasPrefix(mimeType, "image/") }

// AttachmentProblem is why a file of size bytes cannot join the attachments held (their count and
// bytes), or ATTACHMENT_PROBLEM_UNSPECIFIED when it can.
func AttachmentProblem(size int, mimeType string, heldCount, heldBytes int) inabav1.AttachmentProblem {
	switch {
	case size <= 0:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_EMPTY
	case heldCount >= MaxAttachments:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_TOO_MANY
	case IsImage(mimeType) && size > MaxImageBytes:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_IMAGE_TOO_LARGE
	case !IsImage(mimeType) && size > MaxFileBytes:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_FILE_TOO_LARGE
	case heldBytes+size > MaxAttachmentBytes:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_TOTAL_TOO_LARGE
	}
	return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED
}
