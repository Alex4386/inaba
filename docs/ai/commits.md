# Commits

Humans review every change, so each one is made to be read.

- **One feature or fix a commit**, so a reviewer reads one thing at a time. Do not mix a refactor
  into a feature, or two features into one commit.
- Subject: `type(scope): what the user gets`, as a sentence about behaviour, not code:
  `fix(web): a host that does not answer no longer holds back the others' readings`.
  Types: `feat`, `fix`, `refactor`, `test`, `ci`, `build`, `docs`, `chore`, `style`.
- Body (when needed): why, what changed in behaviour, and what was deliberately left out.
  Short; the diff shows the rest.
- Stage only your own changes (`git add <paths>`, never `git add -A` blindly), and never commit
  secrets, `bin/`, `build/` or local settings.
- Commit and push only when asked. Never force-push `main`.

## Before you commit

All of these must pass; CI runs the same:

```sh
gofmt -l .                 # prints nothing
go vet ./... && go build ./...
go test ./...              # at least the packages you touched
cd web && npx tsc -b --noEmit && npx vitest run
make gen && git status --porcelain -- gen web/src/gen apps/apple/InabaKit/Sources   # prints nothing
```

**Enough test coverage.** New or changed logic (a branch, a parser, a rule) comes with tests next
to it that cover its cases, failures and edges included, not one happy path. Swift cannot be built on
Linux: keep Swift edits small, and say so in the commit if you could not build it.

## Pull requests

- **One PR a feature.** Never one big PR for a batch of work: each feature or fix gets its own
  branch and PR, so it is reviewed and merged on its own.
- **Link related PRs.** Work that belongs together is sent as separate PRs that point to each other
  on GitHub (`Related: #12, #14` in the body; `Depends on #12` when one needs another merged first).
- **Test before you open it.** The checks above pass, and the feature was tried in the running
  app; say in the body how it was tested, and what was not.

## Issues

- **A person reads it: keep it short.** No information dumps. Say what is wrong or wanted in a few
  lines; more details are asked for when needed.
- **A bug is its steps to reproduce**: what you did, what happened, what you expected. Nothing else.

## You answer for it

- **Your name is on it, so it is yours.** You are responsible for the code, PRs and issues you
  write. Before submitting a PR or an issue, show it to the user and ask whether it is really good
  to go; submit only once they confirm.
- **What does not follow these rules is closed**, PR or issue, to keep the code's quality.
