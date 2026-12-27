import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { ConnectionGuide } from "./ConnectionGuide";

it("links the MCP setup guide to jobOS skills", () => {
  render(<ConnectionGuide url="https://example.test/mcp" copyText={vi.fn()} />);
  const link = screen.getByRole("link", { name: "Explore jobOS skills and setup" });
  expect(link.getAttribute("href")).toBe("https://ikr.one/skills/jobos/");
});
