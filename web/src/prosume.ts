import { apiURL } from "./api";

export function openReview(url: string, filename: string): Promise<void> {
  const target = new URL(url);
  const id = crypto.randomUUID();
  target.hash = new URLSearchParams({ jobos: location.origin, id }).toString();
  const tab = window.open(target.href, "_blank");
  if (!tab) return Promise.reject(new Error("Allow pop-ups and try Scan in Pro-sume again."));

  return new Promise((resolve, reject) => {
    const controller = new AbortController();
    let sent = false;
    const timeout = window.setTimeout(() => finish("Transfer timed out. Try Scan in Pro-sume again."), 30000);
    function finish(message?: string) {
      clearTimeout(timeout);
      controller.abort();
      window.removeEventListener("message", receive);
      if (message) reject(new Error(message));
      else resolve();
    }
    async function receive(event: MessageEvent) {
      if (event.source !== tab || event.origin !== target.origin || event.data?.id !== id) return;
      if (event.data.type === "prosume:received" && sent) return finish();
      if (event.data.type !== "prosume:ready" || sent) return;
      sent = true;
      try {
        const response = await fetch(apiURL("/api/candidate/resume"), { credentials: "include", signal: controller.signal, cache: "no-store" });
        if (!response.ok) throw new Error();
        const pdf = await response.arrayBuffer();
        if (!controller.signal.aborted) tab!.postMessage({ type: "jobos:pdf", id, filename, pdf }, target.origin, [pdf]);
      } catch {
        finish("Could not send your PDF. Sign in and try again.");
      }
    }
    window.addEventListener("message", receive);
  });
}
