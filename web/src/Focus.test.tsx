import { Provider } from "react-redux";
import { makeStore } from "./store";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import { api } from "./api";
import { Workspace } from "./Focus";
vi.mock("./api", () => ({ api: vi.fn() }));
const jobs = [
  {
    id: "a",
    company: "Alpha",
    title: "Engineer",
    status: "applied",
    action: "Follow up",
    url: "https://example.org/alpha",
  },
  {
    id: "b",
    company: "Beta",
    title: "Designer",
    status: "applied",
    action: "Reply",
    replied: true,
  },
];
beforeEach(() => {
  vi.mocked(api)
    .mockReset()
    .mockResolvedValue({
      jobs,
      first: 10,
      next: 5,
      writable: true,
      admin: true,
    });
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
});
it("links the attention plan to matching board views", async () => {
  render(
    <MemoryRouter>
      <Provider store={makeStore()}><Workspace board={false} /></Provider>
    </MemoryRouter>,
  );
  expect(await screen.findByText("Needs attention · 2")).toBeInTheDocument();
  expect(screen.getByText("View on board →")).toHaveAttribute(
    "href",
    "/board?group=Needs%20attention",
  );
  expect(screen.getByText("50%")).toBeInTheDocument();
});
it("previews a mixed batch and writes only the eligible draft", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter>
      <Provider store={makeStore()}><Workspace board /></Provider>
    </MemoryRouter>,
  );
  await user.click(await screen.findByText("Select all matches"));
  await user.click(screen.getByText("Draft follow-ups"));
  expect(screen.getByText("1 eligible · 1 skipped")).toBeInTheDocument();
  expect(api).toHaveBeenCalledTimes(1);
  await user.click(screen.getByText("Confirm 1"));
  await waitFor(() => expect(screen.getByText(/1 saved/)).toBeInTheDocument());
  const writes = vi
    .mocked(api)
    .mock.calls.filter(([, opts]) => opts?.method === "POST");
  expect(writes).toHaveLength(1);
  expect(JSON.parse(String(writes[0][1]?.body))).toMatchObject({
    kind: "draft",
    job_id: "a",
  });
});

it("opens job details from the whole row with pointer and keyboard", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/board"]}>
      <Provider store={makeStore()}><Workspace board /></Provider>
    </MemoryRouter>,
  );
  const row = await screen.findByRole("row", { name: "Open Alpha, Engineer" });
  await user.click(screen.getByText("Engineer"));
  await waitFor(() => expect(screen.getByRole("dialog")).toBeInTheDocument());
  await user.click(screen.getByText("Close"));

  row.focus();
  await user.keyboard("{Enter}");
  await waitFor(() => expect(screen.getByRole("dialog")).toBeInTheDocument());
});

it("keeps row checkboxes separate from opening details", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/board"]}>
      <Provider store={makeStore()}><Workspace board /></Provider>
    </MemoryRouter>,
  );
  await user.click(await screen.findByRole("checkbox", { name: "Select Alpha" }));
  expect(screen.getByText("1 selected · 2 matches")).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it("lets a posting open independently of the row", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/board"]}>
      <Provider store={makeStore()}><Workspace board /></Provider>
    </MemoryRouter>,
  );
  const link = await screen.findByRole("link", { name: /Posting/ });
  expect(link).toHaveAttribute("href", jobs[0].url);
  await user.click(link);
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("opens an attention card from its text with no nested button", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter>
      <Provider store={makeStore()}><Workspace board={false} /></Provider>
    </MemoryRouter>,
  );
  const card = await screen.findByRole("button", { name: "Open Alpha, Engineer" });
  expect(card.querySelector("button")).toBeNull();
  await user.click(screen.getByText("Engineer"));
  expect(await screen.findByRole("dialog")).toBeVisible();
});
