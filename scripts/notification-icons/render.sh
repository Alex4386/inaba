#!/bin/sh
# The pictures a notification shows by what happened (the event its tag ends in), drawn by icons.py and kept in
# the apps, which show them from their own files: Inaba Yoke's notification extension, Android's drawables and
# the web's service worker; with the web app's own icon and a notification's badge.
# Needs python3 and macOS's Swift.
set -e
cd "$(dirname "$0")"
out=$(mktemp -d)
(cd "$out" && python3 "$OLDPWD/icons.py")
root=../..
web=$root/web/public
mkdir -p "$web/notifications"
# png <name> <size> <to>
png() { swift svg2png.swift "$out/$1.svg" "$3" "$2"; }
for e in turn.ended turn.failed input.needed agent.notified; do
  png "$e" 256 "$root/apps/apple/InabaYokeNotifications/event-$e.png"
  png "$e" 256 "$root/apps/android/app/src/main/res/drawable-nodpi/event_$(echo "$e" | tr . _).png"
  png "$e" 256 "$web/notifications/$e.png"
done
png app 180 "$web/apple-touch-icon.png"
png app 192 "$web/icon-192.png"
png app 512 "$web/icon-512.png"
png badge 96 "$web/badge.png"
rm -r "$out"
