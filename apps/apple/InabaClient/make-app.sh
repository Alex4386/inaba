#!/bin/sh
# Builds Inaba.app: the menu bar app with libinaba linked in, and the inaba CLI and inaba-server inside, signed
# so TCC grants Screen Recording and Accessibility to it. Needs `make libinaba` first.
# SIGN_IDENTITY picks the certificate (default: the keychain's Developer ID Application, else its
# Apple Development; - signs ad hoc, as CI does without the certificate's secrets).
#   apps/apple/InabaClient/make-app.sh && open build/Inaba.app
# VERSION is what the app and its CLI say they are (default: what Go records); `make libinaba` takes it too.
# MAC_ARCHS is the architectures, as libinaba was built for (default: the Makefile's, both kinds of Mac).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
version=${VERSION:-}
# The bundle id is selfupdate.AppID, which inaba update checks an app build by; the minimum
# macOS is the Makefile's, which libinaba is built for. Both are given to Xcode from there.
id=$(sed -n 's/^const AppID = "\(.*\)"$/\1/p' "$root/internal/selfupdate/selfupdate.go")
macos_min=$(sed -n 's/^MACOS_MIN = //p' "$root/Makefile")
archs=${MAC_ARCHS:-$(sed -n 's/^MAC_ARCHS = //p' "$root/Makefile")}
: "${id:?no AppID in internal/selfupdate/selfupdate.go}" "${macos_min:?no MACOS_MIN in the Makefile}" "${archs:?no MAC_ARCHS in the Makefile}"
# Unsigned from Xcode, for the architectures libinaba has; signed below.
xcodebuild -project "$here/../Inaba.xcodeproj" -scheme InabaClient -configuration Release \
  -destination 'generic/platform=macOS' -derivedDataPath "$root/build/xcode" -quiet \
  ONLY_ACTIVE_ARCH=NO ARCHS="$archs" CODE_SIGNING_ALLOWED=NO \
  PRODUCT_BUNDLE_IDENTIFIER="$id" MACOSX_DEPLOYMENT_TARGET="$macos_min" MARKETING_VERSION="${version:-0.0.0}" build
# The CLI, for agents' MCP bridge and for the terminal, and the server, for a Mac that is its own; built without cgo, as released, once for each
# architecture and joined like the app.
for a in $archs; do
  (cd "$root" && GOARCH=$(echo "$a" | sed s/x86_64/amd64/) VERSION=$version sh scripts/release-build.sh -o "build/$a/helpers/" ./cmd/inaba ./cmd/inaba-server)
done
app="$root/build/Inaba.app"
rm -rf "$app"
ditto "$root/build/xcode/Build/Products/Release/Inaba.app" "$app"
mkdir -p "$app/Contents/Helpers"
for h in inaba inaba-server; do
  lipo -create $(for a in $archs; do echo "$root/build/$a/helpers/$h"; done) -output "$app/Contents/Helpers/$h"
done
# TCC remembers an app by its signature: signed by a certificate, the grants outlive rebuilds;
# ad hoc, each build is a new app and asks again.
# A Developer ID, when the keychain has one, is what Gatekeeper lets others open; Apple Development
# runs only here.
ids=$(security find-identity -v -p codesigning 2>/dev/null)
identity=${SIGN_IDENTITY:-$(printf '%s\n' "$ids" | sed -n 's/.*"\(Developer ID Application: .*\)"/\1/p' | head -1)}
identity=${identity:-$(printf '%s\n' "$ids" | sed -n 's/.*"\(Apple Development: .*\)"/\1/p' | head -1)}
identity=${identity:--}
echo "signing as: $identity"
# Notarization wants the hardened runtime and a secure timestamp.
case $identity in
"Developer ID Application:"*) set -- --options runtime --timestamp ;;
*) set -- ;;
esac
codesign --force "$@" --sign "$identity" --identifier "$id.cli" "$app/Contents/Helpers/inaba"
codesign --force "$@" --sign "$identity" --identifier "$id.server" "$app/Contents/Helpers/inaba-server"
codesign --force "$@" --sign "$identity" --identifier "$id" "$app"
echo "$app"
