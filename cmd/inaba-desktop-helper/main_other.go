//go:build !windows && !(linux && !android && (amd64 || arm64))

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "inaba-desktop-helper runs on Windows, and Linux on amd64 and arm64, only")
	os.Exit(1)
}
