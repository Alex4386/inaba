//go:build linux && !android

package portal

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// grant is what is kept of the person at the machine's answer, in a file of the user's alone in the host's data folder:
// the portal's restore token, which shares the screen again without asking (rotated on each start, as the portal hands
// out a new one each time), or when they refused. The helper keeps it, not the host: the token changes while the
// portal's dialog waits, which may take longer than a call over the wire.
type grant struct {
	Token     string    `json:"token,omitempty"`
	RefusedAt time.Time `json:"refused_at,omitzero"`
}

func loadGrant(path string) grant {
	var g grant
	if path == "" {
		return g
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &g)
	}
	return g
}

// save writes g whole or not at all, readable by the user alone; an empty grant removes the file.
func (g grant) save(path string) error {
	if path == "" {
		return nil
	}
	if g == (grant{}) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".desktop-portal-grant-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
