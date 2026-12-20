import { describe, expect, it } from "vitest";
import { extractResumeRows } from "./resume-import";

function makePDF(stream: string): ArrayBuffer {
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    `<< /Length ${new TextEncoder().encode(stream).length} >>\nstream\n${stream}\nendstream`,
  ];
  let pdf = "%PDF-1.4\n";
  const offsets = [0];
  for (const [index, object] of objects.entries()) {
    offsets.push(new TextEncoder().encode(pdf).length);
    pdf += `${index + 1} 0 obj\n${object}\nendobj\n`;
  }
  const xref = new TextEncoder().encode(pdf).length;
  pdf += `xref\n0 ${offsets.length}\n0000000000 65535 f \n`;
  for (const offset of offsets.slice(1)) pdf += `${String(offset).padStart(10, "0")} 00000 n \n`;
  pdf += `trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF`;
  return new TextEncoder().encode(pdf).buffer;
}

describe("extractResumeRows", () => {
  it("keeps the PDF text in page ordered line rows", async () => {
    const pdf = makePDF("BT /F1 12 Tf 72 720 Td (Ada Lovelace) Tj 0 -20 Td (Engineer) Tj ET");
    await expect(extractResumeRows(pdf)).resolves.toMatchObject([
      { sourceId: "pdf-p1-l1", page: 1, kind: "paragraph", runs: [{ text: "Ada Lovelace" }] },
      { sourceId: "pdf-p1-l2", page: 1, kind: "paragraph", runs: [{ text: "Engineer" }] },
    ]);
  });

  it("separates adjacent words drawn at different positions", async () => {
    const pdf = makePDF("BT /F1 12 Tf 72 720 Td (Ada) Tj 30 0 Td (Engineer) Tj ET");
    const [row] = await extractResumeRows(pdf);
    expect(row.runs.map(run => run.text).join("")).toBe("Ada Engineer");
  });

  it("fails on pages with no extractable text", async () => {
    await expect(extractResumeRows(makePDF(""))).rejects.toThrow(/no extractable text|scanned PDFs/);
  });
});
