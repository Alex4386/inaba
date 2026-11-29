//go:build !darwin && !linux && !windows

package desktop

import "errors"

func systemAwake() (func(), error) {
	return nil, errors.New("keeping the screen awake is not supported on this system")
}
