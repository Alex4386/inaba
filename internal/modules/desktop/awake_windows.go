package desktop

import (
	"errors"
	"runtime"
	"syscall"
)

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

var setThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// systemAwake keeps the display and system required, which holds off sleep and the lock that
// follows the screen saver. Windows ties it to the thread that asked, so one thread holds it.
func systemAwake() (func(), error) {
	errc, done := make(chan error), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if r, _, err := setThreadExecutionState.Call(esContinuous | esSystemRequired | esDisplayRequired); r == 0 {
			errc <- errors.New("could not keep the screen awake: " + err.Error())
			return
		}
		errc <- nil
		<-done
		setThreadExecutionState.Call(esContinuous)
	}()
	if err := <-errc; err != nil {
		return nil, err
	}
	return func() { close(done) }, nil
}
