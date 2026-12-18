// Push contains no applicant or job data. Only display counts on the lock screen.
const apiOrigin = (() => {
  try {
    return (new URL(self.location.href).searchParams.get("api") || "").replace(/\/+$/, "");
  } catch {
    return "";
  }
})();

self.addEventListener("push", event => {
  event.waitUntil((async () => {
    let body = "Open the board to check listing deadlines.";
    try {
      const response = await fetch(`${apiOrigin}/api/expiry-digest?push=1`, {
        credentials: apiOrigin ? "include" : "same-origin",
        cache: "no-store",
      });
      if (response.ok) {
        const { expiring, expired } = await response.json();
        const parts = [];
        if (expiring.length) parts.push(expiring.length + " expiring in the next 3 hours");
        if (expired.length) parts.push(expired.length + " expired in the last 3 hours and need verification");
        if (parts.length) body = parts.join(" · ");
      }
    } catch { /* Always show a visible notification, even if offline. */ }
    await self.registration.showNotification("jobOS · Listing deadlines", { body, tag: "jobos-expiry", renotify: true });
  })());
});
self.addEventListener("notificationclick", event => {
  event.notification.close();
  event.waitUntil(self.clients.openWindow("/board?expiry=1"));
});
