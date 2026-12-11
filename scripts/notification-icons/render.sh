#!/bin/sh
# The pictures a notification shows by what happened (the event its tag ends in), drawn by icons.py and kept in
# the apps, which show them from their own files: Inaba Yoke's notification extension and Android's drawables.
# Needs python3, a Chromium (CHROME=) and macOS's sips.
set -e
cd "$(dirname "$0")"
CHROME=${CHROME:-"/Applications/Chromium.app/Contents/MacOS/Chromium"}
out=$(mktemp -d)
(cd "$out" && python3 "$OLDPWD/icons.py")
root=../..
for svg in "$out"/*.svg; do
  e=$(basename "$svg" .svg)
  # Headless Chromium's page is shorter than its window: a taller one, cut to the picture's square from the top.
  "$CHROME" --headless --disable-gpu --hide-scrollbars --default-background-color=00000000 --window-size=1024,1200 --screenshot="$out/$e.png" "file://$svg" >/dev/null 2>&1
  sips --cropToHeightWidth 1024 1024 --cropOffset 0 0 "$out/$e.png" >/dev/null
  sips -Z 256 "$out/$e.png" >/dev/null
  cp "$out/$e.png" "$root/apps/apple/InabaYokeNotifications/event-$e.png"
  cp "$out/$e.png" "$root/apps/android/app/src/main/res/drawable-nodpi/event_$(echo "$e" | tr . _).png"
done
rm -r "$out"
