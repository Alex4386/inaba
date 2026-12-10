//go:build !windows && !(linux && !android)

package desktop

import (
	"io"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// No helper serves the desktop here: the host's own provider does.

func dialHelper([]string) (io.ReadWriteCloser, error)          { return nil, errHelperIdle }
func (s *service) helperFor(*inabav1.DesktopSettings) []string { return nil }
func helperUnreachable(err error) string                       { return err.Error() }
func helperStaleNote(string) string                            { return "" }
