package desktop

import (
	"os"
	"os/exec"
	"strconv"
)

// systemAwake asks caffeinate to keep the display and system from idle sleep, which on a Mac
// is what starts the screen saver and the lock; -w ends it with the host should it die.
func systemAwake() (func(), error) {
	return holdWith(exec.Command("caffeinate", "-d", "-i", "-w", strconv.Itoa(os.Getpid())))
}
