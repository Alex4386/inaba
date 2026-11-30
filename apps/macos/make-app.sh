#!/bin/sh
# Builds inaba.app: the menu bar app with libinaba linked in and the inaba CLI inside, signed
# so TCC grants Screen Recording and Accessibility to it. Needs `make libinaba` first.
# SIGN_IDENTITY picks the certificate (default: the keychain's Developer ID Application, else its
# Apple Development; - signs ad hoc, as CI does without the certificate's secrets).
#   apps/macos/make-app.sh && open build/inaba.app
# VERSION is what the app and its CLI say they are (default: what Go records); `make libinaba` takes it too.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
version=${VERSION:-}
swift build -c release --package-path "$here"
# The CLI, for agents' MCP bridge and for the terminal; built without cgo, as released.
(cd "$root" && VERSION=$version sh scripts/release-build.sh -o build/inaba-cli ./cmd/inaba)
# The bundle id is selfupdate.AppID, which inaba update checks an app build by; the minimum
# macOS is the Makefile's, which libinaba is built for.
id=$(sed -n 's/^const AppID = "\(.*\)"$/\1/p' "$root/internal/selfupdate/selfupdate.go")
macos_min=$(sed -n 's/^MACOS_MIN = //p' "$root/Makefile")
: "${id:?no AppID in internal/selfupdate/selfupdate.go}" "${macos_min:?no MACOS_MIN in the Makefile}"
app="$root/build/inaba.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Helpers"
cp "$here/.build/release/Inaba" "$app/Contents/MacOS/Inaba"
cp "$root/build/inaba-cli" "$app/Contents/Helpers/inaba"
# The icon, from Icon Composer's Inaba.icon: Assets.car for Liquid Glass, Inaba.icns for older macOS.
mkdir -p "$app/Contents/Resources"
xcrun actool "$here/Inaba.icon" --compile "$app/Contents/Resources" --platform macosx \
  --minimum-deployment-target "$macos_min" --app-icon Inaba --output-partial-info-plist "$root/build/icon.plist" > /dev/null
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>$id</string>
  <key>CFBundleName</key><string>inaba</string>
  <key>CFBundleDisplayName</key><string>inaba</string>
  <key>CFBundleExecutable</key><string>Inaba</string>
  <key>CFBundleIconFile</key><string>Inaba</string>
  <key>CFBundleIconName</key><string>Inaba</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version:-0.0.0}</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>$macos_min</string>
  <key>LSUIElement</key><true/>
</dict></plist>
PLIST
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
codesign --force "$@" --sign "$identity" --identifier "$id" "$app"
echo "$app"
