import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { NotFound } from "./public";

function show(ui: ReactNode) {
  return render(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("unknown routes", () => {
  it("offers a workspace link and the project page", () => {
    show(<NotFound />);
    expect(screen.getByRole("heading", { name: "That page is not here." })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to home" })).toHaveAttribute("href", "/home");
    expect(screen.getByRole("link", { name: "ikr.one/jobos" })).toHaveAttribute("href", "https://ikr.one/jobos");
  });
});
