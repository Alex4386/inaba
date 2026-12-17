# Inaba Yoke privacy policy

Inaba Yoke is the iPhone, iPad and Mac app for inaba. It connects to an inaba server: one you run yourself, or one your company runs. This page is about the app.

## What we collect

Nothing. No analytics, no ads, no tracking, no account with us. The one thing that passes through its developer is notifications, and those are sealed so we can't read them (see below).

## What Inaba Yoke sends, and to whom

Only to the inaba server whose address you type in, and only what it takes to use it: your sign-in, and the requests that show and drive your hosts and threads, including what you write to your agents and what they answer.

That server is run by you or your company, on your own machines. Inaba Yoke's developer doesn't run it and can't see what's on it. It notes the addresses your device signed in and was used from (the latest 50), and when, and the device it is on (its model, such as iPhone17,1, its system and version, and Inaba Yoke's version, which the app sends with each request), so you can see them under Signed-In Apps. If whoever runs it turns GeoIP on, the server also looks up roughly where each address is (a city and country), in a database file on the server itself; your address isn't sent anywhere to do it. What it keeps, and for how long, is up to whoever runs it, so ask them for their policy.

## Notifications

Apple only delivers notifications sent by the app's developer, so your server can't reach your phone directly. They go through our push relay at `inaba-relay.alex4386.me` on the way to Apple, but only if whoever runs your server turns the relay on. It's off by default, and while it's off, nothing goes to the relay and Inaba Yoke gets no notifications.

- When you turn notifications on, Inaba Yoke makes a key that never leaves your phone, and gives the relay the push token Apple handed it. The relay gives back a handle with that token locked inside, which Inaba Yoke passes to your server. The relay doesn't keep a list of devices.
- Your server seals each notification to your phone's key before sending it, so the relay only ever forwards something it can't read: not the thread, not the text, not who it's from. Your phone opens it.
- The relay stores nothing. When Apple refuses a notification, it logs that one failed and why, without the token or the content.
- Inaba Yoke on Apple Watch does the same for itself, with its own key that never leaves the watch, so notifications reach it with your phone off or away.

Turning notifications off, or signing out, stops them. On Apple Watch, turn them off in the watch's own notification settings.

## What Inaba Yoke keeps on your phone

- The address of the server you last signed in to, and the id of the sign-in token Inaba Yoke was given, in the app's own settings.
- That token, in the iOS Keychain, readable only by Inaba Yoke on that device. Your password is never kept.
- The notification key, in the Keychain too, shared only with Inaba Yoke's own notification extension and Live Activity so they can open what arrives. On iPhone and iPad it is made in the device's Secure Enclave and never leaves it: what Inaba Yoke keeps is a handle only that device's Secure Enclave can use, in the Keychain and, for the Live Activity, which can't read the Keychain, in Inaba Yoke's own app group folder, out of backups.

On Apple Watch, Inaba Yoke keeps the same: the server's address, the token your phone hands it, and the watch's own notification key, shared only with its notification extension.

Signing out removes the token and the notification key from the device (and from the watch), and revokes the token Inaba Yoke made on the server. The server's address stays, so it's filled in the next time you sign in. Deleting the app removes its settings. A token left behind in the Keychain gets cleared the next time Inaba Yoke is installed and opened.

## Questions

Open an issue: https://github.com/Alex4386/inaba/issues
