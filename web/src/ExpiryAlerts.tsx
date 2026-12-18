import { useEffect, useState } from "react";
import { api, API_ORIGIN } from "./api";

type Settings = { enabled: boolean; public_key: string };
type Notice = { id: string; title: string; company: string; expires_at: string; expiry_source: string };
type Digest = { expiring: Notice[]; expired: Notice[] };

export function ExpiryAlerts({ expanded, onReview }: { expanded: boolean; onReview: () => void }) {
  const supported = window.isSecureContext && "Notification" in window && "serviceWorker" in navigator && "PushManager" in window;
  const [settings, setSettings] = useState<Settings>();
  const [open, setOpen] = useState(expanded);
  const [digest, setDigest] = useState<Digest>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!open) return;
    let stopped = false;
    async function load() {
      try {
        const data = await api<Digest>("/api/expiry-digest");
        if (!stopped) setDigest(data);
        if (supported) {
          const state = await api<Settings>("/api/expiry-alerts");
          if (!stopped) setSettings(state);
        }
      } catch { if (!stopped) setError("Unable to load alerts. Reopen to retry."); }
    }
    void load();
    const timer = window.setInterval(() => { if (!document.hidden) void load(); }, 60000);
    return () => { stopped = true; window.clearInterval(timer); };
  }, [open, supported]);

  async function toggle() {
    if (!settings) return;
    setBusy(true);
    setError("");
    try {
      if (settings.enabled) {
        await api("/api/expiry-alerts", { method: "DELETE" });
        setSettings({ ...settings, enabled: false });
        const worker = await navigator.serviceWorker.getRegistration();
        await (await worker?.pushManager.getSubscription())?.unsubscribe();
      } else {
        if (await Notification.requestPermission() !== "granted") {
          setError("Allow notifications in your browser settings to receive expiry alerts.");
          return;
        }
        const workerURL = API_ORIGIN ? `/expiry-worker.js?api=${encodeURIComponent(API_ORIGIN)}` : "/expiry-worker.js";
        await navigator.serviceWorker.register(workerURL);
        const worker = await navigator.serviceWorker.ready;
        const old = await worker.pushManager.getSubscription();
        if (old) await old.unsubscribe();
        const subscription = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: settings.public_key });
        try {
          await api("/api/expiry-alerts", { method: "PUT", body: JSON.stringify({ endpoint: subscription.endpoint }) });
        } catch (cause) {
          await subscription.unsubscribe();
          throw cause;
        }
        setSettings({ ...settings, enabled: true });
      }
    } catch { setError("Could not change notifications. Check your browser settings and try again."); }
    finally { setBusy(false); }
  }

  function group(label: string, rows: Notice[]) {
    return <div><strong>{label} · {rows.length}</strong>
      {rows.map(row => <div key={row.id}>{row.company} · {row.title} <small className="muted">
        {row.expiry_source !== "employer" ? "Est. " : ""}
        <time dateTime={row.expires_at}>{new Date(row.expires_at).toLocaleString()}</time>
      </small></div>)}
    </div>;
  }

  return <details className="expiry-alerts" open={open} onToggle={e => setOpen(e.currentTarget.open)}>
    <summary>Expiry alerts{settings?.enabled ? " · On" : ""}</summary>
    <p>One notification every three hours when there are deadlines to report. Alerts work while signed in, even with the board closed.</p>
    {supported ? <button type="button" disabled={busy || !settings} onClick={() => void toggle()}>
      {settings?.enabled ? "Turn off notifications" : "Enable notifications"}
    </button> : <p>Push notifications require HTTPS and a supported browser. You can still review the digest here.</p>}
    {error && <p role="alert">{error}</p>}
    {digest?.expiring && digest.expired && <div className="expiry-groups">
      {group("Due in the next 3 hours", digest.expiring)}
      {group("Expired in the last 3 hours", digest.expired)}
    </div>}
    <button type="button" className="quiet" onClick={onReview}>Review all expired listings</button>
  </details>;
}
