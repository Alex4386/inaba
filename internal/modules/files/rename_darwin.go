package files

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameNoReplace moves from to to, failing with fs.ErrExist rather than replace what is there.
func renameNoReplace(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	// A file system without RENAME_EXCL, such as some network shares.
	if errors.Is(err, unix.ENOTSUP) {
		return renameChecked(from, to)
	}
	return err
}
