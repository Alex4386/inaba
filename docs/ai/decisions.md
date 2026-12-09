# Decisions

Choices made on purpose. **None of what is listed under "Intended" is a vulnerability**: do not
report it as one, "fix" it, or add sandboxes, filters, confirmations, redaction or refusals
around it. These hold until the user decides otherwise.

inaba is self-hosted: each person runs it on machines they own, with their own agent logins, and
shares a host only with people they choose. It is a remote control for your own machine, not a
service that runs strangers' code. Everything below follows from that.

## Intended

**The machine is the user's**

- Anyone who can use a host gets a shell on it: host terminals, and a shell in each thread's
  folder. Choose who you share with; that is the boundary.
- Agents run as the host's user, with its whole environment, and can read, write and run anything
  that user can. inaba does not sandbox them or police their file and command tools; the agent's
  own permission prompts are what asks, and inaba shows them to the person. A user who wants a
  sandbox runs the host inside one (a container, a VM, a separate account). Sandboxing in inaba
  itself may come as a feature one day; it is not part of the design now, so do not add it piecemeal.
- Someone who may add projects can browse every folder the host's user can read, to pick one.
- Files attached to a message are put inside the thread's folder, so the agent reads them without
  a prompt.
- The files module keeps to the thread's folder, but for a picture to show: anyone who sees a thread can
  fetch a raster image (told by its name and its first bytes) by its full path from wherever the host's
  user reads, as an agent's answer shows its screenshots and scratch files from the temporary folder.
  Nothing else outside the folder is sent, nothing is saved or changed there, and a share on another
  machine is never looked at.
- The Android app trusts the certificate authorities the person installed on the phone, beside the system's, and
  carries Let's Encrypt's roots for Android 7.0, which lacks them. Self-hosted servers often use a CA of their own; a
  person who installed one meant to trust it. Nothing is pinned.
- The browser module is on by default, and keeps sites' sign-ins between restarts, so the agent
  works in a real, signed-in browser.
- Once the devices module is on, agents may use the devices until the owner turns that off.
- An agent may start and read other threads of its own project.

**People on one host share it**

- Members and managers of a host get every permission on it: they can use its terminal anyway,
  so holding back any part protects nothing.
- People on a host see each other's threads, and act on one no one is driving: answer an agent's
  question or permission prompt, stop a turn, send to the queue, take its driver seat. A thread
  someone drives is theirs to change until they let it go (or go quiet); others watch. Only an
  administrator takes someone else's seat or changes their thread, and a personal host's owner once
  they allow it in the host's settings (off by default). The host enforces this on every
  call that changes a thread or acts in its folder, the relay's and direct connections' alike, from
  the seats the server tells it of; it checks the account, so one's own tabs and devices pass. Calls
  with no person behind them (webhooks, the agent's own tools, the machine's control socket) pass.
  So do an automation's scheduled and webhook runs, whoever drives the thread then; setting one up
  on a thread, or running it by hand, is held to that thread's seat like a message. Renaming,
  pinning and archiving a thread are not edits to its work and stay open to everyone on the host;
  of UpdateThread only its agent and language are held to the seat. (A host terminal is the one
  account's that opened it; everyone can open their own.)
- Taking control of the browser, a device or the desktop takes it from whoever had it, person or
  agent, mid-turn. One person can get in another's way on a shared host; that is sharing, not a
  breach.
- A host's owner, and the server's administrators, can do anything on any host they reach,
  including other people's personal hosts; the one exception is a thread someone else drives,
  which its owner takes over only once the host's settings allow it (an administrator always may).
  An administrator in stealth is not shown in presence.

**Local and machine-to-machine trust**

- The local control socket, and code in the same process, skip permission checks: whoever can
  open the socket is the machine's own user.
- `--listen` gives every permission without sign-in, for local development, on loopback only.
- A host does not sign callers in itself; it enforces what inaba-server says the caller may do.
- Webhooks carry no account and skip the cross-site check; the automation's own secret is what
  admits them.
- The browser's DevTools proxy for the agent takes any origin; the secret token in its path is
  what keeps others out.
- With single sign-on and no access rule, anyone the identity provider accepts gets an account
  (the server warns at start).

## What must hold

The line is around people and accounts, not inside a host:

- One person must not reach a host, account or terminal that is not theirs to reach.
- Nothing outside (another website, another local user, a forged header, a host's answer served
  from the app's origin) may act as a person or claim more than it was given.
- Only this repo's own builds are installed by an update. This repo's GitHub releases are the trust
  root: an update installs what they hold, with no signature or key of inaba's own on top. Whoever
  can change a release can change every host; that is the same as being able to push to the repo.

Do not loosen these to make something work.

Keeping data in, such as other people's threads, sign-ins and settings, is done inside inaba,
best effort: its API, its pages and its relay do not hand out what the caller may not have. Not
past that. Anyone with the host's terminal can open the files on disk (`sqlite3` on the database,
`cat` on a sign-in) as that user; that is not a hole, and scenarios built on it are not findings.
That is why the user is told to be careful when they invite someone (the README's "Choose your
friends wisely, they get a shell"): an invite hands over the machine, and the invite is where that
is decided.

## Asking

- A module that drives the whole machine (desktop) or installs and runs someone else's program
  (devices) is off until the owner turns it on. That is the question; actions after it are not
  asked again.
- Lending something that is the user's own, such as their GitHub sign-in for a nightly update, is
  asked each time.
- Otherwise a confirmation is only for ending other people's work (a restart ends running turns)
  or losing data. Not "for safety".

## Other

- **Versions mix.** Hosts and servers update separately. A change keeps working against older
  ones: a new call rather than a new meaning for an old one, and a fallback where an old peer
  cannot answer.
- **Licensing.** Since every user runs inaba themselves with their own accounts, an SDK's terms
  for hosted services are not a blocker. We're NEVER planning to make this a SaaS, unlike someone.
