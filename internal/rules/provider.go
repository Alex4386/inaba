package rules

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

var providerID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// CheckProviderID fails unless id can name an agent in a host's settings.
func CheckProviderID(id string) error {
	if !providerID.MatchString(id) {
		return errors.New("an id is lowercase letters, digits, - and _, starting with a letter or digit")
	}
	return nil
}

// packageArg is where the package an npx or uvx command runs sits in it, -1 when it runs none.
// shortcut: the first word after the runner that is not a flag, so a flag taking a value before it
// (uvx --from x) is misread; good enough for the registry's commands.
func packageArg(command []string) int {
	if len(command) == 0 || (command[0] != "npx" && command[0] != "uvx") {
		return -1
	}
	for i := 1; i < len(command); i++ {
		if !strings.HasPrefix(command[i], "-") {
			return i
		}
	}
	return -1
}

// splitPackage is an npx or uvx package spec as its name and version: @scope/name@1.2 and
// name==1.2 both name a version, and @latest or none is "".
func splitPackage(spec string) (name, version string) {
	name = spec
	if i := strings.Index(spec, "=="); i > 0 {
		name, version = spec[:i], spec[i+2:]
	} else if i := strings.LastIndex(spec, "@"); i > 0 {
		name, version = spec[:i], spec[i+1:]
	}
	if version == "latest" {
		version = ""
	}
	return name, version
}

// PackageVersion is the version an agent's npx or uvx command is locked to, "" when it follows
// the newest; ok is false when the command runs no such package, so there is nothing to lock.
func PackageVersion(command []string) (version string, ok bool) {
	i := packageArg(command)
	if i < 0 {
		return "", false
	}
	_, version = splitPackage(command[i])
	return version, true
}

// WithPackageVersion is command with its package locked to version, or at @latest when version is
// "": npx and uvx run a bare name from their cache without asking for a newer one. A command
// running no such package comes back as it was.
func WithPackageVersion(command []string, version string) []string {
	i := packageArg(command)
	if i < 0 {
		return command
	}
	name, _ := splitPackage(command[i])
	if version = strings.TrimSpace(version); version == "" {
		version = "latest"
	}
	out := slices.Clone(command)
	out[i] = name + "@" + version
	return out
}
