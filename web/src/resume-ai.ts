import { api } from "./api";

export const resumeLinkPath = "/api/integrations/resume-ai";

export function resumeSource<T = SourceStatus>(action: string, fields: object = {}) {
  return api<T>("/api/resume-ai/source", { method: "POST", body: JSON.stringify({ action, ...fields }) });
}

export function resumeVariant(action: string, jobId: string, fields: object = {}) {
  return api<Variant>("/api/resume-ai/variant", {
    method: "POST",
    body: JSON.stringify({ action, job_id: jobId, ...fields }),
  });
}

export type Mode = "manual" | "auto" | "pdf";
export type LinkAction = "select" | "import" | "tailor";
export type ResumeLink = {
  enabled: boolean;
  status: "disabled" | "disconnected" | "pending_confirmation" | "connected" | "reconnect_required";
  owner_label?: string;
  remote_label?: string;
  challenge?: string;
  scopes?: string[];
  action?: LinkAction;
};
export type Draft = { id: string; revision: number; name?: string; url?: string };
export type SourceStatus = {
  enabled: boolean;
  linked?: boolean;
  source?: Draft & { mode: Mode };
  digest?: string;
  filename?: string;
  consented?: boolean;
  dismissed?: boolean;
};
export type Variant = {
  state?: string;
  id?: string;
  revision?: number;
  digest?: string;
  url?: string;
  editor_url?: string;
  transfer?: string;
  nonce?: string;
  verified?: boolean;
};

export function pdfURL(jobId: string) {
  return "/api/resume-ai/pdf?" + new URLSearchParams({ job_id: jobId });
}

export async function encodePDF(pdf: ArrayBuffer) {
  if (pdf.byteLength > 8 * 1024 * 1024) throw new Error("Choose a PDF no larger than 8 MB.");
  const bytes = new Uint8Array(pdf);
  const chunks: string[] = [];
  for (let i = 0; i < bytes.length; i += 16384) {
    chunks.push(String.fromCharCode(...bytes.subarray(i, i + 16384)));
  }
  return btoa(chunks.join(""));
}

export async function returnPDF(tab: Window, transfer: Variant, save: (pdf: ArrayBuffer, receipt: string) => Promise<void>, signal: AbortSignal) {
  const { transfer: id, nonce, url } = transfer;
  if (!id || !nonce || !url) throw new Error("Resume-AI did not provide a PDF transfer.");
  const target = new URL(url);
  if (target.username || target.password || (target.protocol !== "https:" &&
      !(target.protocol === "http:" && target.origin === location.origin))) {
    throw new Error("The PDF transfer URL is invalid.");
  }
  target.hash = new URLSearchParams({ jobos: location.origin, transfer: id }).toString();

  return new Promise<void>((resolve, reject) => {
    let sent = false;
    let saving = false;
    const timeout = window.setTimeout(() => finish(new Error("The PDF transfer timed out. Try again or upload a PDF.")), 180000);
    const closed = window.setInterval(() => {
      if (tab.closed && !saving) finish(new Error("Resume-AI closed before sending a PDF."));
    }, 500);
    function abort() {
      finish(new DOMException("Cancelled", "AbortError"));
    }
    function finish(error?: unknown) {
      window.clearTimeout(timeout);
      window.clearInterval(closed);
      window.removeEventListener("message", receive);
      signal.removeEventListener("abort", abort);
      if (error) reject(error);
      else resolve();
    }
    async function receive(event: MessageEvent) {
      const data = event.data;
      if (event.source !== tab || event.origin !== target.origin || data?.id !== id) return;
      if (data.type === "resume-ai:ready" && !saving) {
        sent = true;
        tab.postMessage({ type: "jobos:nonce", id, nonce }, target.origin);
      }
      if (data.type !== "resume-ai:pdf" || !sent || saving || data.nonce !== nonce ||
          !(data.pdf instanceof ArrayBuffer) || typeof data.receipt !== "string") return;
      saving = true;
      try {
        await save(data.pdf, data.receipt);
        tab.postMessage({ type: "jobos:received", id, nonce }, target.origin);
        finish();
      } catch (error) {
        finish(error);
      }
    }
    if (signal.aborted) {
      abort();
      return;
    }
    signal.addEventListener("abort", abort, { once: true });
    window.addEventListener("message", receive);
    try {
      tab.location.replace(target.href);
    } catch (error) {
      finish(error);
    }
  });
}
