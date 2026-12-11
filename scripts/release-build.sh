#!/bin/sh
# The release build of the Go binaries: without cgo (the SQLite driver is pure Go), stripped,
# and saying VERSION. CI, the Dockerfile and apps/apple/InabaClient/make-app.sh all build with this.
#   VERSION=v1.2.3 scripts/release-build.sh -o out/ ./cmd/inaba ./cmd/inaba-server
# On Windows and Linux, ./cmd/inaba-desktop-helper too, which ships beside inaba. On Linux it loads libpipewire at run
# time (purego), which links it, and it alone, to the system's C library: inaba itself stays one static binary.
set -eu
CGO_ENABLED=0 exec go build -trimpath -ldflags="-s -w -X 'github.com/Alex4386/inaba/internal/version.version=${VERSION:-}'" "$@"
