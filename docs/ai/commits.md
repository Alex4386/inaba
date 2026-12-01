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

New logic (a branch, a parser, a rule) leaves a small test next to it. Swift cannot be built on
Linux: keep Swift edits small, and say so in the commit if you could not build it.
