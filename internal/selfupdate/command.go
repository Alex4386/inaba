package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/Alex4386/inaba/internal/prompt"
	"github.com/Alex4386/inaba/internal/version"
)

// Command is an update asked for in a terminal: update and ezmode update, of either program.
type Command struct {
	// Restarts is what restarts once the build is in, such as "The host", for the question to say; empty for nothing.
	Restarts string
	// Yes is -y: nothing is asked.
	Yes bool

	channel      string
	check, force bool
}

// Flags adds the flags of an update to f.
func (c *Command) Flags(f *pflag.FlagSet) {
	f.StringVar(&c.channel, "channel", "", "release, pre-release or nightly (default: the channel this build came from)")
	f.BoolVar(&c.check, "check", false, "only say whether there is a newer build")
	f.BoolVar(&c.force, "force", false, "install the build even when it is the one running")
	f.BoolVarP(&c.Yes, "yes", "y", false, "do not ask first: before updating, before using the gh CLI's GitHub sign-in for a nightly, or before restarting what runs here")
}

// Run replaces the running program, called name in the archives, with the newest build of the channel, asking first.
// It says whether it did: not with --check, nor when the newest build is the one running.
func (c *Command) Run(ctx context.Context, name string) (updated bool, err error) {
	now := version.String()
	t, err := Here()
	if err != nil {
		return false, err
	}
	t.Program = name
	if why := t.Refusal(); why != "" {
		return false, errors.New(why)
	}
	channel := c.channel
	if channel == "" {
		channel = ChannelOf(now)
	}
	if !slices.Contains(Channels, channel) {
		return false, fmt.Errorf("no channel %q: it is one of %s", channel, strings.Join(Channels, ", "))
	}
	if channel == Nightly && !c.Yes {
		// The sign-in is the user's, so it is theirs to lend.
		if err := prompt.Confirm("Nightly builds are GitHub Actions artifacts, and downloading them needs your GitHub credentials.\nUse the gh CLI for that?",
			"downloading a nightly build uses your GitHub sign-in through the gh CLI; pass --yes to allow it",
			"not using gh, so nothing was downloaded"); err != nil {
			return false, err
		}
	}
	b, err := Latest(ctx, channel, t.Kind)
	if err != nil {
		return false, err
	}
	if b.Current(now) && !c.force {
		fmt.Printf("%s %s is the newest %s build already.\n", name, now, channel)
		return false, nil
	}
	if c.check {
		fmt.Printf("%s %s can be updated to %s (%s).\n", name, now, b.Version, channel)
		return false, nil
	}
	if !c.Yes {
		question := fmt.Sprintf("Update %s %s to the newest %s build, %s?", name, now, channel, b.Version)
		if c.Restarts != "" {
			question += " " + c.Restarts + " restarts, and anything it is doing ends."
		}
		if err := prompt.Confirm(question,
			"this replaces "+name+"; pass --yes to go ahead without being asked",
			"not updating, so nothing was changed"); err != nil {
			return false, err
		}
	}
	fmt.Printf("Fetching %s (%s)…\n", b.Archive, b.Version)
	said, err := Put(ctx, b, t)
	if err != nil {
		return false, err
	}
	// An app says its inaba's version, whichever program in it asked.
	_, to, found := strings.Cut(said, " version ")
	if !found {
		to = said
	}
	fmt.Printf("Updated %s: %s → %s\n", t.Path, now, to)
	return true, nil
}
