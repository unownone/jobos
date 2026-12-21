import { Button, Label, NativeSelect, Input } from "@unownone/destiny";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { api } from "./api";
import { useKeyedPending } from "./pending";
import {
  encodePDF, pdfURL, resumeLinkPath, resumeSource, resumeVariant, returnPDF,
  type Draft, type LinkAction, type Mode, type ResumeLink, type SourceStatus, type Variant,
} from "./resume-ai";

type ImportPreview = {
  draft: { children: PreviewNode[] };
  warnings?: Array<{ code: string; page?: number }>;
};
type PreviewNode = { text?: string; dates?: string; children?: PreviewNode[] };

// This tab may leave jobOS for OAuth. Keep only a preference hint and ask
// again on return before applying it to the same source revision.
const pendingModeKey = "jobos.resume-ai.pending-mode";
function rememberMode(source?: Draft, mode?: Mode) {
  try {
    if (source && mode) sessionStorage.setItem(pendingModeKey, JSON.stringify([source.id, source.revision, mode]));
    else sessionStorage.removeItem(pendingModeKey);
  } catch {
    if (mode) throw new Error("Allow Resume-AI to create tailored drafts first, then choose the preference in this tab.");
  }
}
function pendingMode(source: SourceStatus["source"]) {
  if (!source) return;
  let value;
  try { value = sessionStorage.getItem(pendingModeKey); } catch { return; }
  return (["manual", "auto"] as const).find((mode) =>
    value === JSON.stringify([source.id, source.revision, mode]) && mode !== source.mode);
}

const IMPORT_WARNINGS: Record<string, string> = {
  link_unconfirmed: "Review links whose source text could not be confirmed.",
  link_unsupported: "Review unsupported links that were omitted.",
  date_unconfirmed: "Check dates against the source PDF.",
  date_without_role: "Check dates whose role could not be identified.",
  observed_font_not_in_catalog: "The draft uses a different font from the source PDF.",
  observed_font_not_verified: "Check the draft’s typography against the source PDF.",
  employer_group_unconfirmed: "Check how content is grouped by employer.",
  role_group_unconfirmed: "Check how content is grouped by role.",
  experience_hierarchy_unconfirmed: "Check the draft’s experience section structure.",
};

function previewLines(nodes: PreviewNode[]): string[] {
  return nodes.flatMap((node) => [
    [node.text, node.dates].filter(Boolean).join(" "),
    ...previewLines(node.children ?? []),
  ].filter(Boolean));
}

function importWarnings(warnings: ImportPreview["warnings"]): string[] {
  return [...new Set(warnings?.map(({ code, page }) => {
    const text = IMPORT_WARNINGS[code] ?? "Review this content against the source PDF.";
    return page ? `Page ${page}. ${text}` : text;
  }))];
}

function message(error: unknown) {
  if (!(error instanceof Error)) return "Resume-AI could not complete this request.";
  switch (error.message) {
    case "resume_account_mismatch":
      return "Resume-AI returned a different account. Reconnect with the linked account, or disconnect to switch accounts.";
    case "resume_link_invalid_or_expired":
      return "The link request expired. Start linking again.";
    case "reconnect_required":
      return "Reconnect your Resume-AI account in Profile.";
    default:
      return error.message;
  }
}

function usePDFReturn(jobId: string, onSaved: (variant: Variant) => Promise<void>) {
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  return async () => {
    const tab = window.open("about:blank", "_blank");
    if (!tab) throw new Error("Allow pop-ups to return a PDF from Resume-AI, or upload the PDF here.");
    const pending = new AbortController();
    controller.current = pending;
    try {
      const transfer = await resumeVariant("review", jobId);
      await returnPDF(tab, transfer, async (pdf, receipt) => {
        const saved = await resumeVariant("upload", jobId, { base64: await encodePDF(pdf), receipt });
        await onSaved(saved);
      }, pending.signal);
    } finally {
      controller.current = null;
      tab.close();
    }
  };
}

export function ResumeAIProfile({ status, offer, filename, refresh, onPDFSaved }: {
  status: SourceStatus;
  offer: boolean;
  filename?: string;
  refresh: () => Promise<SourceStatus | null>;
  onPDFSaved: () => Promise<void>;
}) {
  const location = useLocation();
  const navigate = useNavigate();
  const returned = new URLSearchParams(location.search).get("resume_ai");
  const [expanded, setExpanded] = useState(Boolean(returned));
  const [link, setLink] = useState<ResumeLink>();
  const [drafts, setDrafts] = useState<Draft[]>();
  const [choice, setChoice] = useState("");
  const [importing, setImporting] = useState(false);
  const [preview, setPreview] = useState<(ImportPreview & { digest: string })>();
  const [imported, setImported] = useState<Draft>();
  const [disconnecting, setDisconnecting] = useState(false);
  const [error, setError] = useState("");
  const busy = useKeyedPending();
  const receivePDF = usePDFReturn("", onPDFSaved);
  const suggest = offer && !!filename && !status.dismissed;
  const connected = link?.status === "connected";
  const writable = connected && link.scopes?.includes("write");
  const requestedMode = link?.action === "tailor" && link.challenge ? pendingMode(status.source) : undefined;
  const currentPreview = preview?.digest === status.digest ? preview : undefined;
  const warnings = importWarnings(currentPreview?.warnings);

  useEffect(() => {
    if (!expanded) return;
    let active = true;
    api<ResumeLink>(resumeLinkPath + "/status")
      .then((next) => {
        if (!active) return;
        setLink(next);
        if (next.action === "import" && next.challenge) setImporting(true);
      })
      .catch((err) => { if (active) setError(message(err)); });
    return () => { active = false; };
  }, [expanded]);

  function run(key: string, work: () => Promise<void>) {
    setError("");
    return busy.run(key, async () => {
      try { await work(); }
      catch (err) { setError(message(err)); }
    });
  }

  async function start(action: LinkAction, mode?: Mode) {
    rememberMode(status.source, mode);
    const { authorization_url } = await api<{ authorization_url: string }>(resumeLinkPath + "/start", {
      method: "POST",
      body: JSON.stringify({ action, return_to: location.pathname === "/onboarding" ? "/onboarding" : "/profile" }),
    });
    window.location.assign(authorization_url);
  }

  async function list() {
    const { drafts: items } = await resumeSource<{ drafts: Draft[] }>("list");
    setDrafts(items ?? []);
    setChoice("");
  }

  function chooseExisting() {
    setExpanded(true);
    setImporting(false);
    return run("list", async () => {
      if (!connected && !status.linked) await start("select");
      else await list();
    });
  }

  function chooseImport() {
    setPreview(undefined);
    setImported(undefined);
    setExpanded(true);
    setDrafts(undefined);
    setImporting(true);
    return run("import", async () => {
      const currentLink = link ?? await api<ResumeLink>(resumeLinkPath + "/status");
      setLink(currentLink);
      if (currentLink.status !== "connected" || !currentLink.scopes?.includes("write")) await start("import");
    });
  }

  function decideLink(allow: boolean) {
    return run("link", async () => {
      const next = await api<ResumeLink>(resumeLinkPath + "/confirm", {
        method: "POST", body: JSON.stringify({ challenge: link?.challenge, decision: allow ? "allow" : "deny" }),
      });
      setLink(next);
      rememberMode();
      setImporting(allow && link?.action === "import" && next.status === "connected");
      navigate(location.pathname + location.hash, { replace: true });
      const fresh = await refresh();
      if (allow && requestedMode && next.status === "connected" && next.scopes?.includes("write")) {
        if (!fresh?.source || fresh.source.id !== status.source?.id || fresh.source.revision !== status.source.revision) {
          throw new Error("Check your current résumé and choose a tailoring preference again.");
        }
        await resumeSource("mode", { mode: requestedMode, id: fresh.source.id, revision: fresh.source.revision });
        await refresh();
      }
      if (allow && link?.action === "select" && next.status === "connected") await list();
    });
  }

  async function stageImport() {
    const digest = status.digest;
    const response = await fetch("/api/candidate/resume", { cache: "no-store", credentials: "same-origin" });
    if (!response.ok) throw new Error("Could not read the candidate PDF.");
    const pdf = await response.arrayBuffer();
    const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256", pdf));
    const actual = Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
    if (actual !== digest) {
      await refresh();
      throw new Error("The candidate PDF changed. Review the new file before importing.");
    }
    const { extractResumeRows } = await import("./resume-import");
    const rows = await extractResumeRows(pdf);
    const staged = await resumeSource<ImportPreview>("stage", { digest, rows }).catch(async (err) => {
      // Consent can expire during extraction. Restore the approval step.
      await refresh();
      throw err;
    });
    setPreview({ ...staged, digest });
  }

  async function saveImport() {
    if (!currentPreview) return;
    try {
      const result = await resumeSource<SourceStatus & { imported?: Draft }>("import", {
        digest: currentPreview.digest, draft: currentPreview.draft,
      });
      setImported(result.imported);
    } finally {
      setPreview(undefined);
      await refresh();
    }
  }

  function changeMode(mode: Mode) {
    return run("mode", async () => {
      if (mode !== "pdf" && !link?.scopes?.includes("write")) {
        await start("tailor", mode);
        return;
      }
      await resumeSource("mode", { mode, id: status.source?.id, revision: status.source?.revision });
      await refresh();
    });
  }

  const selected = drafts?.[Number(choice)];
  return (
    <section className={expanded || suggest ? "resume-ai-panel" : "resume-ai-entry"} aria-label="Resume-AI" aria-busy={busy.any || undefined}>
      {suggest && !expanded ? (
        <>
          <h3>Tailor this résumé for each job with Resume-AI</h3>
          <p>Import a copy of this PDF into a private, editable draft. Review changes before using a tailored PDF. Your original stays in jobOS.</p>
          <div className="row">
            <Button type="button" disabled={busy.any} onClick={chooseImport}>Import this PDF</Button>
            <Button type="button" variant="outline" disabled={busy.any} onClick={chooseExisting}>Choose an existing Resume-AI résumé</Button>
            <Button type="button" variant="outline" disabled={busy.any} onClick={() => run("dismiss", async () => {
              await resumeSource("dismiss");
              await refresh();
            })}>Keep PDF only</Button>
          </div>
        </>
      ) : (
        <Button type="button" variant="outline" aria-expanded={expanded} disabled={busy.any} onClick={() => setExpanded(!expanded)}>
          {expanded ? "Close Resume-AI settings" : "Resume-AI settings"}
        </Button>
      )}
      {expanded && <>
        <h3>Resume-AI</h3>
        {returned === "cancelled" && <p role="status">Resume-AI linking was cancelled.</p>}
        {link?.status === "pending_confirmation" && link.challenge ? (
          <>
            <p>Link jobOS account <strong>{link.owner_label}</strong> to Resume-AI account <strong>{link.remote_label}</strong>?</p>
            <p>{link.action === "import" ? "You will be asked to approve the PDF before import." :
              link.action === "tailor" ? "This allows jobOS to create private tailoring drafts." :
                "You can choose a saved résumé after linking."}</p>
            <div className="row">
              <Button type="button" disabled={busy.any} onClick={() => decideLink(true)}>
                {requestedMode === "auto" ? "Confirm link and automatically draft for approved apply packets" :
                  requestedMode === "manual" ? "Confirm link and suggest drafts for jobs I choose" : "Confirm link"}
              </Button>
              <Button type="button" variant="outline" disabled={busy.any} onClick={() => decideLink(false)}>Cancel linking</Button>
            </div>
          </>
        ) : (
          <>
            {connected && <p>Linked to <strong>{link.remote_label}</strong>.</p>}
            {!connected && link?.owner_label && <p>Signed into jobOS as <strong>{link.owner_label}</strong>.</p>}
            {link?.status === "reconnect_required" && <p role="status">Reconnect Resume-AI to continue.</p>}
            <p>Active source: {status.source && status.source.mode !== "pdf" ? (status.source.name || "Resume-AI résumé") : (filename || "No candidate PDF")}</p>
            {link && <div className="row">
              <Button type="button" disabled={busy.any} onClick={() => link.status === "reconnect_required" ? run("link", () => start("select")) : chooseExisting()}>
                {link.status === "reconnect_required" ? "Reconnect Resume-AI" : "Choose an existing Resume-AI résumé"}
              </Button>
              {filename && <Button type="button" variant="outline" disabled={busy.any} onClick={chooseImport}>Import this PDF</Button>}
              {(connected || link.status === "reconnect_required") && <Button type="button" variant="outline" disabled={busy.any} onClick={() => setDisconnecting(true)}>Disconnect Resume-AI</Button>}
            </div>}
            {disconnecting && <>
              <p>Disconnecting stops new Resume-AI work. Imported drafts remain in Resume-AI and saved PDFs remain in jobOS.</p>
              <div className="row">
                <Button type="button" disabled={busy.any} onClick={() => run("disconnect", async () => {
                  setLink(await api<ResumeLink>(resumeLinkPath + "/disconnect", { method: "POST", body: "{}" }));
                  setDisconnecting(false);
                  setDrafts(undefined);
                  setImporting(false);
                  await refresh();
                })}>Confirm disconnect</Button>
                <Button type="button" variant="outline" disabled={busy.any} onClick={() => setDisconnecting(false)}>Cancel</Button>
              </div>
            </>}
            {writable && importing && (
              imported ? (
                <div>
                  <p role="status">Saved {imported.name || "the résumé"} as a private Resume-AI draft. Review it in Resume-AI before choosing it as your source.</p>
                  <div className="row">
                    {imported.url && <a href={imported.url} target="_blank" rel="noopener noreferrer">Review imported draft in Resume-AI</a>}
                    <Button type="button" variant="outline" disabled={busy.any} onClick={chooseExisting}>Choose a source revision</Button>
                  </div>
                </div>
              ) : !status.consented ? (
                <div>
                  <p>Import <strong>{status.filename || filename}</strong> into a new private draft in <strong>{link.remote_label}</strong>? jobOS extracts the text, layout, and links after approval.</p>
                  <div className="row">
                    <Button type="button" disabled={busy.any || !status.digest} onClick={() => run("consent", async () => {
                      await resumeSource("consent", { digest: status.digest });
                      await refresh();
                    })}>Approve PDF import</Button>
                    <Button type="button" variant="outline" disabled={busy.any} onClick={() => setImporting(false)}>Cancel import</Button>
                  </div>
                </div>
              ) : (
                <div>
                  {currentPreview ? <>
                    <h4>Draft preview</h4>
                    {warnings.length > 0 && <ul>
                      {warnings.map((warning) => <li key={warning}>{warning}</li>)}
                    </ul>}
                    <div className="resume-ai-preview">
                      {previewLines(currentPreview.draft.children).map((line, index) => <p key={index}>{line}</p>)}
                    </div>
                    <Button type="button" disabled={busy.any} onClick={() => run("save-import", saveImport)}>Save as a private draft</Button>
                  </> : (
                    <Button type="button" disabled={busy.any} onClick={() => run("extract", stageImport)}>
                      {busy.pending("extract") ? "Extracting PDF…" : "Extract and preview this PDF"}
                    </Button>
                  )}
                  <p>For a PDF that needs extra review, ask your jobOS agent to assist with the import.</p>
                </div>
              )
            )}
            {connected && drafts && (drafts.length ? (
              <div className="row">
                <Label className="field">Resume-AI résumé
                  <NativeSelect value={choice} disabled={busy.any} onChange={(event) => setChoice(event.target.value)}>
                    <option value="">Select a saved revision</option>
                    {drafts.map((draft, index) => <option key={draft.id + draft.revision} value={index}>{draft.name || draft.id} · {draft.revision}</option>)}
                  </NativeSelect>
                </Label>
                <Button type="button" disabled={busy.any || !choice} onClick={() => run("select", async () => {
                  if (!selected) return;
                  await resumeSource("select", { id: selected.id, revision: selected.revision });
                  await refresh();
                  setDrafts(undefined);
                })}>Use selected résumé</Button>
              </div>
            ) : <p>No saved Resume-AI résumés are available.</p>)}
            {connected && status.source && <>
              <Label className="field">Tailoring preference
                <NativeSelect value={status.source.mode} disabled={busy.any} onChange={(event) => changeMode(event.target.value as Mode)}>
                  <option value="pdf">Use candidate PDF only</option>
                  <option value="manual">Suggest tailored drafts for jobs I choose</option>
                  <option value="auto">Automatically draft for approved apply packets</option>
                </NativeSelect>
              </Label>
              {!writable && <Button type="button" variant="outline" disabled={busy.any} onClick={() => run("link", () => start("tailor"))}>Allow Resume-AI to create tailored drafts</Button>}
              <Button type="button" disabled={busy.any} onClick={() => run("pdf", receivePDF)}>
                {filename ? "Replace candidate PDF with selected revision" : "Save selected revision as candidate PDF"}
              </Button>
              {busy.pending("pdf") && <p role="status">Return the saved PDF in the Resume-AI tab.</p>}
              {error && <p>To add a PDF manually, use the candidate PDF upload in your profile.</p>}
            </>}
          </>
        )}
      </>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
  );
}

export function ResumeAIJob({ jobId }: { jobId: string }) {
  const [source, setSource] = useState<SourceStatus>();
  const [variant, setVariant] = useState<Variant>();
  const [writable, setWritable] = useState(false);
  const [error, setError] = useState("");
  const busy = useKeyedPending();
  const receivePDF = usePDFReturn(jobId, async (saved) => setVariant(saved));

  useEffect(() => {
    let active = true;
    resumeSource("status").then(async (next) => {
      if (!active || !next.enabled) return;
      setSource(next);
      if (!next.linked || !next.source || next.source.mode === "pdf") return;
      const link = await api<ResumeLink>(resumeLinkPath + "/status");
      if (!active) return;
      setWritable(Boolean(link.scopes?.includes("write")));
      const current = await resumeVariant("status", jobId);
      if (active) setVariant(current);
    }).catch((err) => { if (active && !(err?.status === 404)) setError(message(err)); });
    return () => { active = false; };
  }, [jobId]);

  if (!source?.enabled || (!variant?.state && (!source.source || source.source.mode === "pdf"))) return null;
  const state = variant?.state === "none" ? undefined : variant?.state;
  function run(key: string, work: () => Promise<void>) {
    setError("");
    return busy.run(key, async () => {
      try { await work(); }
      catch (err) { setError(message(err)); }
    });
  }
  function update(action: string, fields?: object) {
    return run(action, async () => setVariant(await resumeVariant(action, jobId, fields)));
  }
  const canPrepare = writable && source.linked && source.source && source.source.mode !== "pdf";
  const reviewing = state === "draft" || state === "review" || state === "preparing";
  const ready = state === "ready" || state === "pdf_ready";
  const approved = state === "approved" || state === "attached";
  const pdfFields = { id: variant?.id, revision: variant?.revision, digest: variant?.digest };
  return (
    <section className="profile-section resume-ai-panel" aria-label="Job résumé" aria-busy={busy.any || undefined}>
      <h3>Résumé for this job</h3>
      {state === "original" && <p>Candidate PDF selected for this job.</p>}
      {reviewing && <p>Ask your jobOS agent to suggest edits for this job. Review the draft in Resume-AI and return the saved revision to jobOS.</p>}
      {approved && <p>Tailored PDF approved for this job.</p>}
      {variant?.verified === false && (ready || approved) && <p>User-supplied PDF.</p>}
      <div className="row">
        {canPrepare && (!state || state === "original" || state === "failed") && <Button type="button" disabled={busy.any} onClick={() => update("prepare")}>
          {state === "failed" ? "Retry tailored draft" : "Prepare tailored draft"}
        </Button>}
        {reviewing && <>
          {variant?.editor_url && <a href={variant.editor_url} target="_blank" rel="noopener noreferrer">Open draft in Resume-AI</a>}
          <Button type="button" disabled={busy.any} onClick={() => run("transfer", receivePDF)}>Review and return PDF in Resume-AI</Button>
        </>}
        {state && state !== "original" && <Button type="button" variant="outline" disabled={busy.any} onClick={() => update("status")}>Refresh draft status</Button>}
        {(ready || approved) && <a href={pdfURL(jobId)} target="_blank" rel="noopener">View job PDF</a>}
        {ready && <Button type="button" disabled={busy.any} onClick={() => update("approve", pdfFields)}>Approve this PDF for this job</Button>}
        {state !== "original" && source.linked && source.digest && <Button type="button" variant="outline" disabled={busy.any} onClick={() => update("original")}>Use candidate PDF for this job</Button>}
      </div>
      {reviewing && <Label className="field">Upload a user-supplied PDF
        <Input type="file" accept="application/pdf" disabled={busy.any} onChange={(event) => {
          const input = event.currentTarget;
          const file = input.files?.[0];
          input.value = "";
          if (file) void run("upload", async () => {
            setVariant(await resumeVariant("upload", jobId, { ...pdfFields, base64: await encodePDF(await file.arrayBuffer()) }));
          });
        }} />
      </Label>}
      {(!source.linked || !writable) && <p><Link to="/profile?resume_ai=start">Open Resume-AI settings</Link></p>}
      {busy.pending("transfer") && <p role="status">Review and return the saved PDF in the Resume-AI tab.</p>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
  );
}
