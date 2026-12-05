//go:build !windows

package devices

import (
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/proc"
)

func TestTheHubEndsWithTheHost(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	// A hub that would run on, and a child it started, as an emulator's tools.
	cmd := exec.Command(node, leash, "-e", `require("child_process").spawn(process.execPath, ["-e", "setInterval(() => {}, 1000)"]); setInterval(() => {}, 1000)`)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	group, err := proc.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(group.Kill)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	time.Sleep(500 * time.Millisecond)
	// The host's end closes, as when it is killed.
	stdin.Close()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the hub ran on with its host gone")
	}
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(-cmd.Process.Pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatal("what the hub started ran on")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
