# inaba client privacy policy

The inaba client is what runs on your own computer and makes it a host: the inaba app on the Mac, and the `inaba` command everywhere. It connects to an inaba server: one you run yourself, or one your company runs. This page is about the client.

## What we collect

Nothing. No analytics, no tracking, no account with us. Nothing the client does reaches its developer.

## What the client sends, and to whom

**Your inaba server.** Everything you do in inaba goes through the server you connect the client to: your threads, what you write to your agents and what they answer, files, terminals. That server is run by you or your company. What it keeps, and for how long, is up to whoever runs it, so ask them for their policy.

**GitHub, for updates.** Updates come from inaba's releases on GitHub. When you install inaba with its install script, check for an update or install one, the client asks GitHub's API for the list of releases and downloads the one it installs from GitHub. Like any website, GitHub sees your IP address, the time, and that the request comes from inaba (`inaba-update`, or `inaba-install` from the install script), and handles that under [GitHub's privacy statement](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement). Nothing about you or your threads is sent.

- Checking on a schedule is off until you turn it on in the host's settings. While it's off, the client only asks GitHub when you check or update.
- Nightly builds are only downloadable by someone signed in to GitHub, so updating to one uses your own GitHub sign-in (the `gh` command), and inaba asks you each time.

**Others, only when you use what needs them.**

- Listing the agents you can add asks the public Agent Client Protocol registry (`cdn.agentclientprotocol.com`) for its list, at most once an hour.
- Turning on the devices module installs its tools with `npm`, from the npm registry.
- Your agents (Claude Code, Codex and the others) talk to their own providers with your own sign-ins. inaba doesn't see or change that; their providers' policies apply.

## What the client keeps on your computer

Its settings, its sign-in to your server, and the threads' history, in the client's own folder (on the Mac, `~/Library/Application Support/inaba`). The browser module keeps the sites' sign-ins there too, so your agents work in a signed-in browser. Removing the folder removes all of it.

## Questions

Open an issue: https://github.com/Alex4386/inaba/issues
