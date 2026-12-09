# Conventions

## Shaping Conventions
- **Smallest complete change.** Reuse the helper, component or constant that already exists
  before adding one; no options, abstractions or "for later" code nobody asked for. But finish
  everything the change needs: callers, tests, every locale, generated code.
- **One source of truth.** A value, list, limit or rule lives in one place and the rest import
  it. Do not retype a proto value in TS or Swift, a limit in an error message, or a path by hand.
- **Don't repeat yourself.** Logic written twice is fixed once and broken in the other place. When
  the code you need already exists, call it; when you are about to copy a block, make it a shared
  function, component or hook and use it from both places. Before writing a helper, search for one.
  Across languages, go through `cmd/libinaba` (the Go code over FFI) rather than writing it again
  in Swift or another language. Only when a platform strictly requires its own version, write it
  again, say in a comment which code it duplicates, and ask the user before going on. 
  - **Exceptions:** If it is strictly platform dependent or more costly to write platform agnostic code
    for those section (such as markdown parsing, which requires reinventing the wheel instead of using 
    existing frameworks), those cases are allowed.
- **Every platform.** The host runs on Linux, macOS and Windows; CI tests Linux and Windows, so
  macOS is on you. Code with OS-specific files (`_darwin.go`, `_windows.go`, …) is vetted with
  `GOOS=… go vet`. Unix file modes and pids in lock files do not exist on Windows.
- **Validate at the edges** (requests, config files, paths from agents); trust inside.
- **Do NOT reinvent the wheel**: If there is existing framework or library that can do the same job,
  Use that. instead of implementing from scratch. DO NOT waste tokens on edge cases that others have previously solved for decades.
- **Follow existing standards if applicable**
  Same as do not reinvent the wheel. Most of the time what you are going to implement has adequate standards first. Use it for maximizing compatibility for later job.  
- **DO NOT REINVENT THE CONVENTIONS**:  
  There are conventionally called endpoints or reserved words for doing actions. (such as: `callback`, `hook`, etc.)  
  - bad example: naming oAuth2 callback endpoint as "signed-in" or "post-signin"
- **RFCs aren't golden print, use how they are used IRL**:  
  Some bad RFCs aren't widely adopted because absolute scruinity of real world. Do not use novelty RFC spec and call it a day. Your search tools aren't decorations, search up and find real world use and adapt. 

## Code Conventions
- for Web APIs, We follow RESTful APIs.
- versioning first! start with `/v1`, unless it is not affected by versions (e.g. `/healthz`)
- For nested element, make sure the path reflects the ownerships relations.
  - Bad Example: `/v1/threads/:threadId?hostId={hostId}`
  - Good Example: `/v1/hosts/:hostId/threads/:threadId`
- If you NEED flat architecture on nested element: do the following.
  1. Create flat API: `/v1/elements/:elementId`
  2. Create ownership based nested API: `/v1/elements/:elementId/blah`
  3. Setup `307 Temporary Redirect` for nested API: `/v1/hosts/:hostId/elements/:elementId/*` -> `/v1/elements/:elementId`
- Use `302 Found` or `307 Temporary Redirect`, we aren't Doctor Strange that we know the future ID allocation won't conflict, and remotely clear browser cache.
- **Proto is a wire format.** Fields are only added, never renumbered or retyped; hosts and
  servers of different versions talk to each other. A new RPC instead of a new meaning for an old
  one (an old host ignores fields it does not know, and would do the wrong thing). After editing a
  `.proto`, run `make gen` and commit what it writes.
- **Comments say why**, in plain sentences, in the voice of the code around them. Not what the
  next line does. A known limit gets `// shortcut: <the limit>, <when to do better>`.
- **Translations.** A UI string goes in `web/src/lib/locales/en.ts` (English, which defines the keys) and in
`web/src/lib/locales/{ko,ja,zh-Hans,zh-Hant,...}.ts`. Numbers in messages are interpolated, not typed.

## Documentation Conventions

- **Docs are for people.** `README.md` and `docs/*.md` are read by humans: write them the way the
  README is written, short and plain, only what someone needs to set up and use inaba. No dumps of
  internals, every edge case, or what the code already says.
- **Notes for agents go in `docs/ai/`**: handovers, context for the next session, how a part works.
  Anything about the design (architecture, where things live, how parts talk) changes often: say at
  the top that it may be out of date and the source comes first, and read the source before acting
  on it.
- **Human needs to still review the 'AI' notes**: Don't write a longest-sentence-in-the-world-without-proper-line-spacing-etc.  
  That makes the note unintelligible and can not find discrepancies with the design.  
  You still need to make sure the notes are eligible. not minified junk.
- **No insecure start-up bs marketing headings**: "How It works", "My Decision" or stuff aren't really viable for reading
  instead use heading for "sections" where the texts vastly changes. Do not try to SELL or ADVERTIZE it in Readme.  
  It won't and never intends to be a product, unlike someone.