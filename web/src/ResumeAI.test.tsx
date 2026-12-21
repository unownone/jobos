import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { ResumeAIJob, ResumeAIProfile } from "./ResumeAI";
import { returnPDF, type SourceStatus } from "./resume-ai";
import { extractResumeRows } from "./resume-import";

vi.mock("./api", () => ({ api: vi.fn() }));
vi.mock("./resume-import", () => ({ extractResumeRows: vi.fn() }));
afterEach(() => { vi.unstubAllGlobals(); sessionStorage.clear(); });
const fetchApi = vi.mocked(api);
const sourcePath = "/api/resume-ai/source";
const variantPath = "/api/resume-ai/variant";
const linkPath = "/api/integrations/resume-ai";
const status: SourceStatus = { enabled: true, digest: "pinned-pdf", filename: "candidate.pdf" };
const savedDraft = { id: "draft", revision: 4, name: "Engineering" };

function renderProfile(next: SourceStatus, options: { offer?: boolean; callback?: boolean } = {}) {
  const refresh = vi.fn().mockResolvedValue(next);
  const onPDFSaved = vi.fn().mockResolvedValue(undefined);
  const renderView = (record: SourceStatus) => (
    <MemoryRouter initialEntries={[options.callback ? "/profile?resume_ai=confirm" : "/profile"]}>
      <ResumeAIProfile status={record} offer={Boolean(options.offer)} filename={record.filename} refresh={refresh} onPDFSaved={onPDFSaved} />
    </MemoryRouter>
  );
  return { ...render(renderView(next)), renderView, refresh, onPDFSaved };
}

describe("Resume-AI profile", () => {
  beforeEach(() => { fetchApi.mockReset(); });

  it("dismisses the offer without contacting Resume-AI", async () => {
    const user = userEvent.setup();
    fetchApi.mockResolvedValue({ ...status, dismissed: true });
    const { rerender, renderView, refresh } = renderProfile(status, { offer: true });
    await user.click(screen.getByRole("button", { name: "Keep PDF only" }));
    expect(fetchApi).toHaveBeenCalledExactlyOnceWith(sourcePath, { method: "POST", body: '{"action":"dismiss"}' });
    expect(refresh).toHaveBeenCalledOnce();
    rerender(renderView({ ...status, dismissed: true }));
    expect(screen.queryByRole("button", { name: "Keep PDF only" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Resume-AI settings" })).toBeVisible();
  });

  it("shows both accounts before allowing the link and separately pins a selected revision", async () => {
    const user = userEvent.setup();
    fetchApi.mockImplementation(async (path) => {
      if (path === linkPath + "/status") return { status: "pending_confirmation", remote_label: "other@example.com", owner_label: "owner@example.com", challenge: "challenge", action: "select" };
      if (path === linkPath + "/confirm") return { status: "connected", remote_label: "other@example.com", scopes: ["read"] };
      return { drafts: [savedDraft] };
    });
    renderProfile({ enabled: true }, { callback: true });
    expect(await screen.findByText("other@example.com")).toBeVisible();
    expect(screen.getByText("owner@example.com")).toBeVisible();
    expect(fetchApi.mock.calls.map(([path]) => path)).toEqual([linkPath + "/status"]);
    await user.click(screen.getByRole("button", { name: "Confirm link" }));
    const draftPicker = await screen.findByRole("combobox", { name: "Resume-AI résumé" });
    expect(screen.getByRole("button", { name: "Use selected résumé" })).toBeDisabled();
    await user.selectOptions(draftPicker, within(draftPicker).getByRole("option", { name: "Engineering · 4" }));
    await user.click(screen.getByRole("button", { name: "Use selected résumé" }));
    expect(fetchApi).toHaveBeenCalledWith(linkPath + "/confirm", { method: "POST", body: '{"challenge":"challenge","decision":"allow"}' });
    expect(fetchApi).toHaveBeenCalledWith(sourcePath, { method: "POST", body: '{"action":"select","id":"draft","revision":4}' });
  });

  it.each(["allow", "deny"])("preserves automatic tailoring across OAuth and waits for confirmation (%s)", async (decision) => {
    const user = userEvent.setup();
    const profile: SourceStatus = { ...status, linked: true, source: { ...savedDraft, mode: "manual" } };
    const connected = { status: "connected", scopes: ["read"] };
    fetchApi.mockResolvedValueOnce(connected)
      .mockResolvedValueOnce({ authorization_url: "#oauth" })
      .mockResolvedValueOnce({ status: "pending_confirmation", action: "tailor", challenge: "upgrade" })
      .mockResolvedValueOnce({ ...connected, scopes: ["read", "write"] })
      .mockResolvedValueOnce({});
    const first = renderProfile(profile);
    await user.click(screen.getByRole("button", { name: "Resume-AI settings" }));
    await user.selectOptions(await screen.findByRole("combobox", { name: "Tailoring preference" }), "auto");
    expect(fetchApi).toHaveBeenCalledWith(linkPath + "/start", { method: "POST", body: '{"action":"tailor","return_to":"/profile"}' });
    first.unmount();
    renderProfile(profile, { callback: true });
    const confirm = await screen.findByRole("button", { name: /Confirm link and automatically draft for approved apply packets/ });
    expect(fetchApi.mock.calls.some(([path]) => path === sourcePath)).toBe(false);
    await user.click(decision === "allow" ? confirm : screen.getByRole("button", { name: "Cancel linking" }));
    expect(fetchApi.mock.calls.filter(([path]) => path === sourcePath)).toEqual(decision === "allow"
      ? [[sourcePath, { method: "POST", body: '{"action":"mode","mode":"auto","id":"draft","revision":4}' }]] : []);
  });

  it("requires a separate approval for the named PDF even with a connected account", async () => {
    const user = userEvent.setup();
    fetchApi.mockResolvedValue({ status: "connected", remote_label: "owner@example.com", scopes: ["read", "write"] });
    renderProfile({ ...status, linked: true }, { offer: true });
    await user.click(screen.getByRole("button", { name: "Import this PDF" }));
    expect(await screen.findByText("candidate.pdf", { selector: "strong" })).toBeVisible();
    expect(fetchApi.mock.calls.every(([path]) => path === linkPath + "/status")).toBe(true);
    await user.click(screen.getByRole("button", { name: "Approve PDF import" }));
    expect(fetchApi).toHaveBeenCalledWith(sourcePath, { method: "POST", body: '{"action":"consent","digest":"pinned-pdf"}' });
  });
  it("restores the approval step when import consent expires during extraction", async () => {
    const user = userEvent.setup();
    const consent = { ...status, digest: "ab", linked: true, consented: true };
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, arrayBuffer: async () => new ArrayBuffer(4) }));
    vi.stubGlobal("crypto", { subtle: { digest: vi.fn().mockResolvedValue(new Uint8Array([0xab]).buffer) } });
    vi.mocked(extractResumeRows).mockResolvedValue([]);
    fetchApi.mockImplementation(async (path) => {
      if (path === linkPath + "/status") return { status: "connected", scopes: ["read", "write"] };
      throw new Error("confirm this PDF in jobOS before importing");
    });
    const { rerender, renderView, refresh } = renderProfile(consent, { offer: true });
    refresh.mockImplementation(async () => {
      const expired = { ...consent, consented: false };
      rerender(renderView(expired));
      return expired;
    });
    await user.click(screen.getByRole("button", { name: "Import this PDF" }));
    await user.click(await screen.findByRole("button", { name: "Extract and preview this PDF" }));
    expect(await screen.findByRole("button", { name: "Approve PDF import" })).toBeEnabled();
    expect(screen.getByRole("alert")).toHaveTextContent("confirm this PDF in jobOS before importing");
    expect(fetchApi.mock.calls.filter(([path]) => path === sourcePath)).toHaveLength(1);
  });

  it("stages a verified PDF preview before saving a separate private draft", async () => {
    const user = userEvent.setup();
    const consent = { ...status, digest: "ab", linked: true, consented: true };
    const rows = [{ sourceId: "p1:1", page: 1, kind: "paragraph" as const, runs: [{ text: "Ada Lovelace" }] }];
    const draft = { children: [{ children: [{ text: "Ada Lovelace" }] }] };
    const pdf = new Uint8Array([37, 80, 68, 70]).buffer;
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, arrayBuffer: async () => pdf }));
    vi.stubGlobal("crypto", { subtle: { digest: vi.fn().mockResolvedValue(new Uint8Array([0xab]).buffer) } });
    vi.mocked(extractResumeRows).mockResolvedValue(rows);
    fetchApi.mockImplementation(async (path, init) => {
      if (path === linkPath + "/status") return { status: "connected", remote_label: "owner@example.com", scopes: ["read", "write"] };
      const { action } = JSON.parse(String(init?.body));
      if (action === "stage") return { draft, warnings: [{ code: "link_unconfirmed", page: 1 }] };
      if (action === "import") return { imported: savedDraft };
      throw new Error("Unexpected action " + action);
    });
    renderProfile(consent, { offer: true });
    await user.click(screen.getByRole("button", { name: "Import this PDF" }));
    await user.click(await screen.findByRole("button", { name: "Extract and preview this PDF" }));
    expect(await screen.findByText("Ada Lovelace")).toBeVisible();
    expect(screen.getByText("Page 1. Review links whose source text could not be confirmed.")).toBeVisible();
    expect(fetchApi).toHaveBeenCalledWith(sourcePath, { method: "POST", body: JSON.stringify({ action: "stage", digest: "ab", rows }) });
    expect(fetchApi.mock.calls.some(([, init]) => String(init?.body).includes('"action":"import"'))).toBe(false);
    await user.click(screen.getByRole("button", { name: "Save as a private draft" }));
    expect(fetchApi).toHaveBeenCalledWith(sourcePath, { method: "POST", body: JSON.stringify({ action: "import", digest: "ab", draft }) });
    expect(await screen.findByText(/Saved Engineering as a private Resume-AI draft/)).toBeVisible();
    expect(fetchApi.mock.calls.some(([, init]) => String(init?.body).includes('"action":"select"'))).toBe(false);
  });

});

describe("Resume-AI job PDF", () => {
  beforeEach(() => { fetchApi.mockReset(); });

  it("leaves PDF-only jobs without variant or provider requests", async () => {
    fetchApi.mockResolvedValue({ ...status, linked: true, source: { ...savedDraft, mode: "pdf" } });
    render(<MemoryRouter><ResumeAIJob jobId="job/1" /></MemoryRouter>);
    await vi.waitFor(() => expect(fetchApi).toHaveBeenCalledOnce());
    expect(fetchApi).toHaveBeenCalledWith(sourcePath, { method: "POST", body: '{"action":"status"}' });
    expect(screen.queryByRole("region", { name: "Job résumé" })).not.toBeInTheDocument();
  });

  it("binds approval to the exact job, fork revision, and returned digest", async () => {
    const user = userEvent.setup();
    const variant = { state: "ready", id: "fork", revision: 7, digest: "pdf-digest" };
    fetchApi.mockImplementation(async (path, init) => {
      if (path === sourcePath) return { ...status, linked: true, source: { ...savedDraft, mode: "manual" } };
      if (path === linkPath + "/status") return { status: "connected", scopes: ["read", "write"] };
      return JSON.parse(String(init?.body)).action === "approve" ? { ...variant, state: "approved" } : variant;
    });
    render(<MemoryRouter><ResumeAIJob jobId="job/1" /></MemoryRouter>);
    const approve = await screen.findByRole("button", { name: /approve this PDF/i });
    expect(screen.getByRole("link", { name: "View job PDF" })).toHaveAttribute("href", "/api/resume-ai/pdf?job_id=job%2F1");
    await user.click(approve);
    expect(fetchApi).toHaveBeenCalledWith(variantPath, { method: "POST", body: '{"action":"approve","job_id":"job/1","id":"fork","revision":7,"digest":"pdf-digest"}' });
    expect(await screen.findByText("Tailored PDF approved for this job.")).toBeVisible();
  });

  it("accepts the PDF only from the provider tab after the nonce exchange", async () => {
    const tab = { closed: false, postMessage: vi.fn(), location: { replace: vi.fn() } } as unknown as Window;
    const save = vi.fn().mockResolvedValue(undefined);
    const pdf = new Uint8Array([37, 80, 68, 70]).buffer;
    const origin = "https://resumes.example";
    const returning = returnPDF(tab, { transfer: "transfer", nonce: "nonce", url: origin + "/revision" }, save, new AbortController().signal);
    const ready = { type: "resume-ai:ready", id: "transfer" };
    const data = { type: "resume-ai:pdf", id: "transfer", nonce: "nonce", pdf, receipt: "receipt" };
    function receive(payload: object, source = tab, sender = origin) {
      window.dispatchEvent(new MessageEvent("message", { data: payload, origin: sender, source }));
    }
    receive(ready, tab, "https://other.example");
    receive(ready, window);
    receive(data);
    expect(save).not.toHaveBeenCalled();
    expect(tab.postMessage).not.toHaveBeenCalled();
    receive(ready);
    expect(tab.postMessage).toHaveBeenCalledWith({ type: "jobos:nonce", id: "transfer", nonce: "nonce" }, origin);
    receive({ ...data, nonce: "wrong" });
    expect(save).not.toHaveBeenCalled();
    receive(data);
    await returning;
    expect(save).toHaveBeenCalledExactlyOnceWith(pdf, "receipt");
    expect(tab.postMessage).toHaveBeenLastCalledWith({ type: "jobos:received", id: "transfer", nonce: "nonce" }, origin);
  });

  it("rejects a cross-origin HTTP transfer URL", async () => {
    const tab = { postMessage: vi.fn(), location: { replace: vi.fn() } } as unknown as Window;
    await expect(returnPDF(tab, { transfer: "transfer", nonce: "nonce", url: "http://resumes.example/revision" }, vi.fn(), new AbortController().signal))
      .rejects.toThrow("The PDF transfer URL is invalid.");
    expect(tab.location.replace).not.toHaveBeenCalled();
  });
});
