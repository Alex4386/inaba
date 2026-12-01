# dmgbuild's settings for Inaba.app's disk image (make dmg): the app beside a link to Applications to drag it
# onto, as Mac apps come. dmgbuild writes the window's layout itself, so it needs no Finder or AppleScript.
#   dmgbuild -s apps/apple/InabaClient/dmg.py -D app=build/Inaba.app -D background=build/dmg-background.tiff Inaba build/inaba.dmg
import os.path

app = defines["app"]
files = [app]
symlinks = {"Applications": "/Applications"}
# The volume wears the app's icon.
icon = os.path.join(app, "Contents/Resources/Inaba.icns")
# LZFSE: smaller than zlib, and every macOS Inaba.app runs on opens it.
format = "ULFO"
# The size .github/files/dmg-background.svg is drawn at; its arrow runs between the two icons below.
window_rect = ((200, 200), (540, 320))
background = defines["background"]
icon_size = 128
icon_locations = {os.path.basename(app): (140, 140), "Applications": (400, 140)}
