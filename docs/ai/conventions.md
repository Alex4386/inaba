# Conventions

- **Smallest complete change.** Reuse the helper, component or constant that already exists
  before adding one; no options, abstractions or "for later" code nobody asked for. But finish
  everything the change needs: callers, tests, every locale, generated code.
- **One source of truth.** A value, list, limit or rule lives in one place and the rest import
  it. Do not retype a proto value in TS or Swift, a limit in an error message, or a path by hand.
- **Proto is a wire format.** Fields are only added, never renumbered or retyped; hosts and
  servers of different versions talk to each other. A new RPC instead of a new meaning for an old
  one (an old host ignores fields it does not know, and would do the wrong thing). After editing a
  `.proto`, run `make gen` and commit what it writes.
- **Comments say why**, in plain sentences, in the voice of the code around them. Not what the
  next line does. A known limit gets `// shortcut: <the limit>, <when to do better>`.
- **Translations.** A UI string goes in `web/src/lib/i18n.tsx` (English and Korean) and in
  `web/src/lib/locales/{ja,zh-Hans,zh-Hant}.ts`. Numbers in messages are interpolated, not typed.
- **Every platform.** The host runs on Linux, macOS and Windows; CI tests Linux and Windows, so
  macOS is on you. Code with OS-specific files (`_darwin.go`, `_windows.go`, …) is vetted with
  `GOOS=… go vet`. Unix file modes and pids in lock files do not exist on Windows.
- **Validate at the edges** (requests, config files, paths from agents); trust inside.
