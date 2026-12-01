//go:build !linux && !darwin

package files

// renameNoReplace moves from to to, failing with fs.ErrExist rather than replace what is there.
func renameNoReplace(from, to string) error {
	return renameChecked(from, to)
}
