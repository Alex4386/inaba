#!/bin/sh
# Wraps the harness in an app bundle, signed ad hoc, so TCC grants Screen Recording and
# Accessibility to it rather than to the terminal that runs it. Launch it with open:
#   contrib/macos/InabaHarness/make-app.sh
#   open -n build/InabaHarness.app --stdout /tmp/harness.log --stderr /tmp/harness.log --args check --request
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
swift build -c release --package-path "$here"
app="$root/build/InabaHarness.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$here/.build/release/InabaHarness" "$app/Contents/MacOS/InabaHarness"
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>dev.inaba.harness</string>
  <key>CFBundleName</key><string>InabaHarness</string>
  <key>CFBundleExecutable</key><string>InabaHarness</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.1</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>14.0</string>
  <key>LSUIElement</key><true/>
</dict></plist>
PLIST
# The bundle's identity is what TCC remembers; ad hoc, it changes with every build.
codesign --force --sign - --identifier dev.inaba.harness "$app"
echo "$app"
