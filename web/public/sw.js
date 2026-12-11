// inaba's service worker: it only shows push notifications and opens the thread one points at.
// Plain JavaScript in public/, so Vite copies it to /ui/sw.js unchanged.

// The UI's base, /ui/: push.ts registers this worker with it as its scope.
const base = new URL(self.registration.scope).pathname;

// The events there is a picture of (scripts/notification-icons).
const events = ["turn.ended", "turn.failed", "input.needed", "agent.notified"];
const event = (tag) => events.find((e) => tag?.endsWith(`/${e}`));

// Which of the shown notifications, by index, the withdrawals remove: those of a listed tag sent (at, the
// server's milliseconds; 0 from before it was kept) no later than it was withdrawn. A copy of Go's
// rules.Withdrawn (internal/rules/withdraw.go), as a worker cannot reach it; web/src/lib/withdraw.test.ts
// checks it against Go's cases.
const withdrawn = (shown, ws) => shown.flatMap((n, i) => (ws.some((w) => w.tag === n.tag && (n.at || 0) <= w.before) ? [i] : []));

// Closes the notifications the server took back: their question was answered, or their thread read.
const withdraw = async (ws) => {
  const shown = await self.registration.getNotifications();
  for (const i of withdrawn(shown.map((n) => ({ tag: n.tag, at: n.data?.at })), ws)) shown[i].close();
};

self.addEventListener("push", (event) => {
  let m = {};
  try {
    m = event.data ? event.data.json() : {};
  } catch {
    // Still show one: a push that shows nothing counts against the site in Chrome.
  }
  // Only Chromium's browsers are sent these (internal/push), which let a push now and then show nothing.
  if (Array.isArray(m.withdraw)) {
    event.waitUntil(withdraw(m.withdraw));
    return;
  }
  event.waitUntil(
    self.registration.showNotification(m.title || "inaba", {
      body: m.body || "",
      // The thread and kind of event, so a newer note of the same kind replaces the older one,
      // with renotify so the replacement still sounds; a browser shows a same-tag one silently otherwise.
      tag: m.tag || undefined,
      renotify: Boolean(m.tag),
      // A question waits for its answer, so it stays on screen until handled.
      requireInteraction: Boolean(m.high),
      // What happened, by the event the tag ends in (thread/turn.failed), as the apps show it; the app's icon
      // for one without. PNGs: a notification does not take an SVG in Chrome. The badge is Android's status bar mark.
      icon: event(m.tag) ? `${base}notifications/${event(m.tag)}.png` : `${base}icon-192.png`,
      badge: `${base}badge.png`,
      data: { url: m.url || base, at: m.at || 0 },
    }),
  );
});

// The page hands on what the server took back while no push could say it (lib/push.ts).
self.addEventListener("message", (event) => {
  if (event.origin === self.location.origin && Array.isArray(event.data?.withdraw)) event.waitUntil(withdraw(event.data.withdraw));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const url = event.notification.data?.url || base;
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((tabs) => {
      // An open app tab moves to the thread itself, so its state and connection are kept; the
      // API reference at /ui/docs.html is no app tab, nor is a thread's tab in a window of its own
      // (/ui/popout.html, or a thread's /tabs/ address).
      // shortcut: a tab still on the sign-in screen drops the move, as only the workspace listens; have it ack and fall back to openWindow if that bites.
      const tab = tabs.find((c) => {
        const path = new URL(c.url).pathname;
        return path.startsWith(base) && !path.startsWith(`${base}docs`) && !path.startsWith(`${base}popout`) && !path.includes("/tabs/");
      });
      if (!tab) return self.clients.openWindow(url);
      tab.postMessage({ navigate: url });
      return tab.focus();
    }),
  );
});

// The browser replaced the subscription; tell the server the new one. Not every browser fires
// this, so the app also registers its subscription again each time it loads.
// shortcut: the old endpoint's device row stays until a push to it answers gone; send the old endpoint along for the server to drop if stale rows confuse people.
self.addEventListener("pushsubscriptionchange", (event) => {
  const options = event.oldSubscription?.options ?? event.newSubscription?.options;
  // Without the old options there is no server key to subscribe with; the person turns push on again.
  if (!event.newSubscription && !options?.applicationServerKey) return;
  event.waitUntil(
    (event.newSubscription ? Promise.resolve(event.newSubscription) : self.registration.pushManager.subscribe(options)).then((sub) => {
      const json = sub.toJSON();
      // Typed out: the worker is served as is, outside the bundle, so the generated NotificationService is out of reach.
      return fetch("/inaba.v1.NotificationService/RegisterDevice", {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ platform: "PUSH_PLATFORM_WEB", endpoint: json.endpoint, p256dh: json.keys?.p256dh, auth: json.keys?.auth, label: "Browser" }),
      });
    }),
  );
});
