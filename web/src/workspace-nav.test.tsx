import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { Shell } from "./hub";

vi.mock("./api", async (importOriginal) => ({
  ...await importOriginal<typeof import("./api")>(),
  api: vi.fn().mockResolvedValue({}),
}));

it("keeps the primary destinations available when moving between workspaces", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/board?approve=apply&job_id=j1"]}>
      <Shell me={{ actor: "ada", role: "admin" }}>Workspace content</Shell>
    </MemoryRouter>,
  );
  const primary = within(screen.getByRole("navigation", { name: "Hub" }));
  expect(primary.getAllByRole("link").map((link) => link.textContent))
    .toEqual(["Home", "Humans", "Agents"]);
  expect(screen.queryByRole("link", { name: "Resume AI" })).toBeNull();
  expect(screen.getByRole("link", { name: "ikr.one" })).toHaveAttribute("href", "https://ikr.one/");
  expect(primary.getByRole("link", { name: "Humans" })).toHaveAttribute("aria-current", "true");

  const humans = within(screen.getByRole("navigation", { name: "Humans workspace" }));
  expect(humans.getByRole("link", { name: "Discovery & pipeline" })).toHaveAttribute("aria-current", "page");
  await user.click(humans.getByRole("link", { name: "Profile & resume" }));
  expect(humans.getByRole("link", { name: "Profile & resume" })).toHaveAttribute("aria-current", "page");

  await user.click(primary.getByRole("link", { name: "Agents" }));
  const agents = within(screen.getByRole("navigation", { name: "Agents workspace" }));
  await user.click(agents.getByRole("link", { name: "Integrations" }));
  expect(agents.getByRole("link", { name: "Integrations" })).toHaveAttribute("aria-current", "page");
  expect(primary.getByRole("link", { name: "Agents" })).toHaveAttribute("aria-current", "true");

  await user.click(primary.getByRole("link", { name: "Home" }));
  expect(primary.getByRole("link", { name: "Home" })).toHaveAttribute("aria-current", "page");
  expect(screen.queryByRole("navigation", { name: "Agents workspace" })).toBeNull();
});

it("shows the login link in the signed-out shell", () => {
  render(<MemoryRouter><Shell>Public content</Shell></MemoryRouter>);
  expect(screen.getByRole("link", { name: "Log in" })).toHaveAttribute("href", "/login");
  expect(screen.queryByRole("navigation", { name: "Hub" })).toBeNull();
  expect(screen.getByRole("link", { name: "Resume AI" })).toHaveAttribute("href", "https://resumes.ikr.one/");
  expect(screen.getByRole("link", { name: "Prosume" })).toHaveAttribute("href", "https://resume.ikr.one/");
  expect(screen.getByRole("link", { name: "Hire a Cat" })).toHaveAttribute("href", "https://hire-a-cat.com/");
});
