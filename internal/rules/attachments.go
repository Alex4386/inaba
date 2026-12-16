package rules

import (
	"strings"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The host's caps on a message's files. The apps check them as files are added, through libinaba,
// so a refusal shows before the upload.
const (
	MaxAttachments = 20
	// An image sent in the message itself, for the agent to see.
	MaxImageBytes = 5 << 20
	// A file sent in the message itself, by apps from before uploads.
	MaxFileBytes = 10 << 20
	// All the files a message carries in itself.
	MaxAttachmentBytes = 20 << 20
	// A file uploaded ahead of its message (UploadAttachment), and each piece it goes up in.
	MaxUploadBytes = 1 << 30
	MaxUploadPiece = 4 << 20
)

// IsImage reports whether a file of this type goes to the agent as an image rather than a file.
func IsImage(mimeType string) bool { return strings.HasPrefix(mimeType, "image/") }

// Inline reports whether a file goes in its message itself, as an image the agent is shown, beside the
// inlineHeld bytes the message carries already; any other file is uploaded first (UploadAttachment).
func Inline(size int, mimeType string, inlineHeld int) bool {
	return IsImage(mimeType) && size <= MaxImageBytes && inlineHeld+size <= MaxAttachmentBytes
}

// AttachmentProblem is why a file of size bytes cannot join the attachments held, or
// ATTACHMENT_PROBLEM_UNSPECIFIED when it can. A file too large to go in the message is uploaded,
// so the bytes held do not limit it; they stay a parameter for libinaba's callers.
func AttachmentProblem(size int, _ string, heldCount, _ int) inabav1.AttachmentProblem {
	switch {
	case size <= 0:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_EMPTY
	case heldCount >= MaxAttachments:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_TOO_MANY
	case size > MaxUploadBytes:
		return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_FILE_TOO_LARGE
	}
	return inabav1.AttachmentProblem_ATTACHMENT_PROBLEM_UNSPECIFIED
}
