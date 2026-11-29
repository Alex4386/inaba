package embed

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// pathMark brackets the PATH in the shell's output, apart from what its startup files print.
const pathMark = "__inaba_path__"

// adoptLoginPath gives the process the PATH the user's shell sets up, once: an app opened
// from the Finder gets only launchd's /usr/bin:/bin:/usr/sbin:/sbin, so the agents' npx,
// node and the like, from Homebrew or a version manager, are not found.
var adoptLoginPath = sync.OnceFunc(func() {
	if runtime.GOOS != "darwin" {
		return
	}
	sh := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Interactive too, as version managers are set up in .zshrc; the timeout covers one that waits.
	out, err := exec.CommandContext(ctx, sh, "-ilc", `printf '`+pathMark+`%s`+pathMark+`' "$PATH"`).Output()
	if err != nil {
		return
	}
	if p := mergePath(between(string(out)), os.Getenv("PATH")); p != "" {
		os.Setenv("PATH", p)
	}
})

func between(out string) string {
	_, rest, ok := strings.Cut(out, pathMark)
	p, _, ok2 := strings.Cut(rest, pathMark)
	if !ok || !ok2 {
		return ""
	}
	return p
}

// mergePath is the shell's PATH followed by what the process had that it lacks.
func mergePath(shell, had string) string {
	if shell == "" {
		return ""
	}
	dirs := filepath.SplitList(shell)
	for _, d := range filepath.SplitList(had) {
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}
