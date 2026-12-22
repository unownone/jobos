import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { NotFound } from "./public";

function show(ui: ReactNode) {
  return render(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("unknown routes", () => {
  it("offers a workspace link, the project page, and the portfolio credit", () => {
    show(<NotFound />);
    expect(screen.getByRole("heading", { name: "That page is not here." })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to home" })).toHaveAttribute("href", "/home");
    expect(screen.getByRole("link", { name: "ikr.one/projects/jobos" })).toHaveAttribute("href", "https://ikr.one/projects/jobos/");
    expect(screen.getByRole("link", { name: "ikr.one" })).toHaveAttribute("href", "https://ikr.one/");
    expect(screen.getByRole("link", { name: "GitHub" })).toHaveAttribute("href", "https://github.com/unownone/jobos");
    expect(screen.getByRole("link", { name: "Resume AI" })).toHaveAttribute("href", "https://resumes.ikr.one/");
    expect(screen.getByRole("link", { name: "Prosume" })).toHaveAttribute("href", "https://resume.ikr.one/");
    expect(screen.getByRole("link", { name: "Hire a Cat" })).toHaveAttribute("href", "https://hire-a-cat.com/");
    expect(screen.getByText(/Made with love by/)).toBeInTheDocument();
    for (const name of ["ikr.one", "GitHub", "Resume AI", "Prosume", "Hire a Cat"]) {
      const rel = (screen.getByRole("link", { name }).getAttribute("rel") ?? "")
        .toLowerCase()
        .split(/\s+/)
        .filter(Boolean);
      expect(rel).not.toContain("nofollow");
    }
  });
});
