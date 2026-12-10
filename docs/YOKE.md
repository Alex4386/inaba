# Inaba Yoke

The web UI is fine on a phone. Fine. Inaba Yoke is the app for when "fine" stops being enough: inaba on your iPhone and iPad (and on the Mac, as the iPad app), and later on Android too.

| Platform | State |
| --- | --- |
| iPhone, iPad, Mac | your hosts, projects and threads: talk to agents, start threads, look at files and changes, and run your hosts' settings |
| Android | not yet. Someday |

## Getting it

It's headed for the App Store. Until then, build it yourself: open `apps/apple/Inaba.xcodeproj`, pick the InabaYoke scheme, set your team under Signing & Capabilities, and run. More in [apps/apple](../apps/apple/README.md).

## Signing in

Type or paste your server's address (a whole page address from the web UI works too), then sign in the way your server offers:

- **Name and password**, plus the code from your authenticator app if your account has two-step sign-in.
- **A passkey**.
- **Single sign-on**, if your server has it set up.

It all happens on your server's own sign-in page, in the sheet iOS shows for signing in, so it's the same as in the browser.

Inaba Yoke never keeps your password. It makes an API token for the device instead, named like `Inaba Yoke on iPhone, Dec 1, 2026`, and keeps it in the Keychain. You'll find it under Signed-in apps in your profile in the web UI, and signing it out there signs that device out. Signing out in Inaba Yoke revokes it too. Changing your password signs your apps out as well unless you clear **Sign out signed-in apps too**; a password an administrator sets for you always does.

## Recent

Besides going host, then project, then thread, you can see every host's threads in one list: **Recent**. On iPhone and Android it's a tab in the bar at the bottom, beside **Projects** (your hosts, then their projects); on iPad and the Mac it's at the top of the hosts in the sidebar (as All Inboxes is in Mail). Threads that need you come first, then those working, then the rest, newest first. Each says its project and, if you have more than one host, its host. Hosts that are offline, or whose threads can't be read just now (with why), are listed under them. The app opens on whichever of the two you used last, and on iPhone each tab remembers where you were in it.

## Threads and terminals

Once you open a host, the bar at the bottom (on the Mac, a switch at the bottom of the list) switches between its **Threads** and its **Terminals** (the shells running on the host itself), each with its own list and its own button: New Thread or New Terminal. The Terminals tab shows how many of them are running. The app remembers which of the two you used last. If the host's terminal module is off, you just get the threads, with no bar.

## Privacy

Inaba Yoke collects nothing: no analytics, no ads, no tracking, no account with us. The [privacy policy](./YOKE-PRIVACY.md) says it properly.

### "Data Not Collected"? Really?

Really. Your data does leave the phone, sure. But it goes to the server *you* typed in, which you or your company runs on your own machines. Apple only calls it "collected" when it leaves so that the developer (or their partners) can get at it. I can't see your server. I don't want to see your server.

The one thing that passes through me is notifications, when your server sends them: they go through my push relay to reach Apple. The relay only ever gets them sealed to your phone, so it forwards what it can't read, and it keeps nothing.
