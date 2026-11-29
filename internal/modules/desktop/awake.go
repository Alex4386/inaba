package desktop

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// keepAwake holds the system awake, display and all, so the screen neither sleeps nor locks,
// until release is called. A variable for tests.
var keepAwake = systemAwake

// refusedWithin is how long a holding command gets to fail, as one refused the hold does at once.
const refusedWithin = 300 * time.Millisecond

// holdWith runs a command that holds the system awake while it runs, and ends it on release.
func holdWith(cmd *exec.Cmd) (release func(), err error) {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("this system has no " + cmd.Path + " to keep the screen awake with")
		}
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		return nil, errors.New("could not keep the screen awake: " + strings.TrimSpace(stderr.String()+" "+errString(err)))
	case <-time.After(refusedWithin):
	}
	return func() {
		_ = cmd.Process.Kill()
		<-exited
	}, nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
