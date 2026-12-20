import type { TextItem } from "pdfjs-dist/types/src/display/api";

export type ResumeEvidenceRun = {
  text: string;
  bold?: boolean;
  italic?: boolean;
  link?: { href: string; evidence: "explicit-source" | "exact-annotation-span" | "ambiguous" };
};

export type ResumeEvidenceRow = {
  sourceId: string;
  page: number;
  kind: "header" | "heading" | "experience-heading" | "employer" | "role" | "bullet" | "paragraph";
  runs: ResumeEvidenceRun[];
  observedFont?: string;
};

const MAX_PAGES = 1000;
const MAX_ROWS = 60;
const MAX_TEXT = 100_000;
const MAX_LINE = 10_000;

/** Extracts visible text as page ordered lines, retaining the source wording verbatim. */
export async function extractResumeRows(pdf: ArrayBuffer): Promise<ResumeEvidenceRow[]> {
  if (!pdf || typeof pdf.byteLength !== "number" || pdf.byteLength === 0) throw new Error("The PDF is empty.");
  const pdfjs = await import("pdfjs-dist");
  pdfjs.GlobalWorkerOptions.workerSrc = new URL("../node_modules/pdfjs-dist/build/pdf.worker.min.mjs", import.meta.url).toString();
  const document = await pdfjs.getDocument({ data: new Uint8Array(pdf) }).promise;
  try {
    if (document.numPages < 1 || document.numPages > MAX_PAGES) throw new Error("The PDF has too many pages to import.");
    const rows: ResumeEvidenceRow[] = [];
    let totalChars = 0;
    for (let pageNo = 1; pageNo <= document.numPages; pageNo++) {
      const page = await document.getPage(pageNo);
      const [content, annotations] = await Promise.all([page.getTextContent(), page.getAnnotations()]);
      const scale = 1;
      const viewport = page.getViewport({ scale });
      const items = content.items.filter((item): item is TextItem => "str" in item && !!item.str.trim());
      if (!items.length) throw new Error(`Page ${pageNo} has no extractable text; scanned PDFs are not supported.`);

      const lineGroups: { y: number; entries: { item: TextItem; x: number; y: number }[] }[] = [];
      for (const item of items) {
        const x = item.transform[4];
        const y = item.transform[5];
        let group = lineGroups.find((candidate) => Math.abs(candidate.y - y) <= Math.max(2, Math.abs(item.transform[3]) * 0.2));
        if (!group) {
          group = { y, entries: [] };
          lineGroups.push(group);
        }
        group.entries.push({ item, x, y });
      }
      lineGroups.sort((a, b) => b.y - a.y);
      const links = annotations.filter((annotation) => annotation.subtype === "Link" && typeof annotation.url === "string" && annotation.url)
        .map((annotation) => ({ href: annotation.url!, rect: viewport.convertToViewportRectangle(annotation.rect) }));
      for (const [lineIndex, group] of lineGroups.entries()) {
        group.entries.sort((a, b) => a.x - b.x);
        const segments: { text: string; font: string; x1: number; y1: number; x2: number; y2: number }[] = [];
        for (const { item, x, y } of group.entries) {
          const prior = segments[segments.length - 1];
          const width = Math.max(item.width, 0);
          const fontSize = Math.max(1, Math.abs(item.transform[3]));
          if (prior && prior.font === item.fontName && x <= prior.x2 + 0.5) {
            prior.text += item.str;
            prior.x2 = Math.max(prior.x2, x + width);
          } else {
            segments.push({ text: item.str, font: item.fontName, x1: x, y1: y - fontSize * 0.25, x2: x + width, y2: y + fontSize });
          }
        }
        // PDF.js may represent word separators as individual whitespace-only items.
        // Restore visible gaps while keeping the annotated runs separate.
        for (let i = 1; i < segments.length; i++) {
          const left = segments[i - 1], right = segments[i];
          const gap = right.x1 - left.x2;
          if (gap > Math.max(0.6, (left.y2 - left.y1) * 0.08) && !/\s$/.test(left.text) && !/^\s/.test(right.text)) {
            left.text += " ";
          }
        }
        const text = segments.map((segment) => segment.text).join("");
        if (!text.trim()) continue;
        totalChars += text.length;
        if (text.length > MAX_LINE || totalChars > MAX_TEXT) throw new Error("The PDF text exceeds the import size limit.");
        const runs: ResumeEvidenceRun[] = segments.map((segment) => {
          const rect = viewport.convertToViewportRectangle([segment.x1, segment.y1, segment.x2, segment.y2]);
          const [ax1, ay1, ax2, ay2] = [Math.min(rect[0], rect[2]), Math.min(rect[1], rect[3]), Math.max(rect[0], rect[2]), Math.max(rect[1], rect[3])];
          const matched = links.filter(({ rect: linkRect }) => {
            const [lx1, ly1, lx2, ly2] = [Math.min(linkRect[0], linkRect[2]), Math.min(linkRect[1], linkRect[3]), Math.max(linkRect[0], linkRect[2]), Math.max(linkRect[1], linkRect[3])];
            return ax1 >= lx1 - 1 && ax2 <= lx2 + 1 && ay1 >= ly1 - 1 && ay2 <= ly2 + 1;
          });
          const link = matched.length === 1 ? { href: matched[0].href, evidence: "exact-annotation-span" as const } : undefined;
          const run: ResumeEvidenceRun = { text: segment.text };
          if (/bold|black|heavy|semibold/i.test(segment.font)) run.bold = true;
          if (/italic|oblique/i.test(segment.font)) run.italic = true;
          if (link) run.link = link;
          return run;
        });
        if (runs.some(run => run.text.length > 2000)) throw new Error("A text span exceeds the import limit. Use assisted import.");
        if (runs.length > 40) throw new Error(`Page ${pageNo}, line ${lineIndex + 1} has too many styled spans to import safely.`);
        if (rows.length === MAX_ROWS) throw new Error("The PDF has too many text lines to import safely.");
        rows.push({ sourceId: `pdf-p${pageNo}-l${lineIndex + 1}`, page: pageNo, kind: "paragraph", runs,
          ...(segments[0]?.font ? { observedFont: segments[0].font.slice(0, 150) } : {}) });
      }
    }
    if (!rows.length) throw new Error("The PDF contains no extractable text.");
    return rows;
  } finally {
    await document.destroy();
  }
}
