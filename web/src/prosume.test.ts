import { afterEach, expect, it, vi } from "vitest";
import { openReview } from "./prosume";

const origin = "https://studio.example";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

it("sends the PDF only once to the matching studio tab and origin", async () => {
  const tab = { postMessage: vi.fn() } as unknown as Window;
  const open = vi.fn().mockReturnValue(tab);
  const pdf = new ArrayBuffer(24);
  const fetch = vi.fn().mockResolvedValue({ ok: true, arrayBuffer: async () => pdf });
  vi.stubGlobal("open", open);
  vi.stubGlobal("fetch", fetch);
  const done = openReview(origin + "/review", "sample.pdf");
  const target = new URL(open.mock.calls[0][0]);
  expect(target.href).not.toContain("sample.pdf");
  const id = new URLSearchParams(target.hash.slice(1)).get("id");
  function send(type: string, from = origin, source = tab, key = id) {
    window.dispatchEvent(new MessageEvent("message", { source, origin: from, data: { type, id: key } }));
  }
  send("prosume:ready", "https://another.example");
  send("prosume:ready", origin, window);
  send("prosume:ready", origin, tab, "other");
  expect(fetch).not.toHaveBeenCalled();
  send("prosume:ready");
  send("prosume:ready");
  await vi.waitFor(() => expect(tab.postMessage).toHaveBeenCalledWith(
    { type: "jobos:pdf", filename: "sample.pdf", pdf, id }, origin, [pdf],
  ));
  send("prosume:received");
  await done;
  expect(fetch).toHaveBeenCalledOnce();
});

it("reports blocked pop-ups and transfer timeouts", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("open", vi.fn().mockReturnValueOnce(null).mockReturnValue({}));
  await expect(openReview(origin, "file.pdf")).rejects.toThrow("pop-ups");
  const result = expect(openReview(origin, "file.pdf")).rejects.toThrow("timed out");
  vi.advanceTimersByTime(30000);
  await result;
});
