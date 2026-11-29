package hostrun

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// lock holds path for this process alone, so one machine runs one host whatever data each
// uses; the file says who holds it, for the refusal. The OS lets go when the process ends.
func lock(path, data string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("host lock %s: %w", path, err)
	}
	if err := tryLock(f); err != nil {
		b, _ := os.ReadFile(path)
		f.Close()
		who := strings.TrimSpace(string(b))
		if who == "" {
			who = "another process"
		}
		return nil, fmt.Errorf("another inaba host runs on this machine (%s): stop it first, or quit the inaba app", who)
	}
	f.Truncate(0)
	f.WriteAt([]byte("pid "+strconv.Itoa(os.Getpid())+", data "+data+"\n"), 0)
	return func() { f.Truncate(0); f.Close() }, nil
}
