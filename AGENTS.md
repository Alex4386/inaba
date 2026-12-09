# AGENTS.md

How to work on inaba. Short on purpose; the details are in [docs/ai](docs/ai).

## The code is the truth

The conventions in [docs/ai/conventions.md](docs/ai/conventions.md) and
[docs/ai/commits.md](docs/ai/commits.md), and the choices in [docs/ai/decisions.md](docs/ai/decisions.md),
are rules: follow them. **Everything else written down
(architecture, where things live, how a part works, this repo's other docs) describes the code as
it was, and may be out of date. The code is always the truth.**

- Before changing anything, read the code you are about to touch and what calls it, and check
  `git log` for the area: recent commits say why things are the way they are.
- Where the code and a document disagree, go by the code.
- When your change makes a document wrong, or you find one that already is, fix the document in the
  same change where you can, so the next reader starts from something closer to true.
- Another session may be working in the same repo at the same time: pull before you start, and do
  not touch changes that are not yours.
- `README.md` and `docs/*.md` are for people; notes written for agents go in `docs/ai/` (see
  [conventions](docs/ai/conventions.md)).

## Then read

- [docs/ai/conventions.md](docs/ai/conventions.md): how code is written here.
- [docs/ai/conventions.apple.md](docs/ai/conventions.apple.md): on top of those, for the Apple apps.
- [docs/ai/conventions.android.md](docs/ai/conventions.android.md): on top of those, for the Android app (a draft).
- [docs/ai/commits.md](docs/ai/commits.md): one feature a commit, how to word it, and the checks before it.
- [docs/ai/decisions.md](docs/ai/decisions.md): what was chosen on purpose, above all about safety, and why.
- [docs/ai/architecture.md](docs/ai/architecture.md): the parts and where they live.
