import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Landing, Start } from "./public";
import { useSession } from "./session";

vi.mock("./session", () => ({
  useSession: vi.fn(),
}));

const session = vi.mocked(useSession);

function show(ui: ReactNode) {
  return render(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("public session chrome", () => {
  beforeEach(() => {
    session.mockReset();
  });

  it("holds the account actions on a pending control while the session loads", () => {
    session.mockReturnValue({ status: "loading", me: null });
    show(<Landing />);
    const pending = screen.getAllByText("Checking session…");
    expect(pending).toHaveLength(2);
    for (const node of pending) {
      expect(node).toHaveClass("is-pending");
      expect(node).toHaveAttribute("aria-busy", "true");
      expect(node).toHaveAttribute("aria-disabled", "true");
    }
    expect(screen.queryByRole("link", { name: "Log in" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Log in or create an account" })).toBeNull();
  });

  it("uses one pending control on the start page", () => {
    session.mockReturnValue({ status: "loading", me: null });
    show(<Start />);
    expect(screen.getAllByText("Checking session…")).toHaveLength(1);
  });

  it("links to the board once the session is in", () => {
    session.mockReturnValue({ status: "in", me: { actor: "ada" } });
    show(<Landing />);
    const links = screen.getAllByRole("link", { name: "Open board" });
    expect(links).toHaveLength(2);
    for (const link of links) expect(link).toHaveAttribute("href", "/board");
  });

  it("links signed-out visitors to login", () => {
    session.mockReturnValue({ status: "out", me: null });
    show(<Landing />);
    expect(screen.getByRole("link", { name: "Log in" })).toHaveAttribute("href", "/login");
    expect(screen.getByRole("link", { name: "Log in or create an account" })).toHaveAttribute(
      "href",
      "/login"
    );
  });
});
