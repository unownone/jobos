import { readFileSync } from "node:fs";
import { act, render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PendingButton, Scaffold, useKeyedPending } from "./pending";

describe("useKeyedPending", () => {
  it("stays on until every overlapping run of that key finishes", async () => {
    const { result } = renderHook(() => useKeyedPending());
    let releaseFirst!: () => void;
    let releaseSecond!: () => void;
    const first = new Promise<void>((resolve) => {
      releaseFirst = resolve;
    });
    const second = new Promise<void>((resolve) => {
      releaseSecond = resolve;
    });
    let doneFirst!: Promise<unknown>;
    let doneSecond!: Promise<unknown>;
    act(() => {
      doneFirst = result.current.run("save", () => first);
      doneSecond = result.current.run("save", () => second);
    });
    expect(result.current.pending("save")).toBe(true);
    expect(result.current.pending("other")).toBe(false);
    await act(async () => {
      releaseFirst();
      await doneFirst;
    });
    expect(result.current.pending("save")).toBe(true);
    await act(async () => {
      releaseSecond();
      await doneSecond;
    });
    expect(result.current.pending("save")).toBe(false);
    expect(result.current.any).toBe(false);
  });

  it("clears the key when the task throws", async () => {
    const { result } = renderHook(() => useKeyedPending());
    let caught: unknown;
    await act(async () => {
      try {
        await result.current.run("save", async () => {
          throw new Error("nope");
        });
      } catch (err) {
        caught = err;
      }
    });
    expect(caught).toBeInstanceOf(Error);
    expect(result.current.pending("save")).toBe(false);
  });
});

describe("PendingButton", () => {
  it("shows the pending label and blocks clicks while pending", () => {
    const clicks: string[] = [];
    const { rerender } = render(
      <PendingButton type="submit" pending pendingLabel="Saving…" onClick={() => clicks.push("click")}>
        Save
      </PendingButton>,
    );
    const button = screen.getByRole("button", { name: "Saving…" });
    expect(button).toBeDisabled();
    expect(button).toHaveClass("is-pending");
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button).toHaveAttribute("type", "submit");
    button.click();
    expect(clicks).toEqual([]);
    rerender(
      <PendingButton type="submit" pending={false} pendingLabel="Saving…" onClick={() => clicks.push("click")}>
        Save
      </PendingButton>,
    );
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("keeps the idle label when disabled by a sibling task", () => {
    render(
      <PendingButton pending={false} disabled pendingLabel="Saving…">
        Save
      </PendingButton>,
    );
    const button = screen.getByRole("button", { name: "Save" });
    expect(button).toBeDisabled();
    expect(button).not.toHaveClass("is-pending");
    expect(button).not.toHaveAttribute("aria-busy");
  });
});

describe("Scaffold", () => {
  it("exposes a busy status with one line per row", () => {
    render(<Scaffold rows={4} label="Loading jobs…" />);
    const status = screen.getByRole("status");
    expect(status).toHaveAttribute("aria-busy", "true");
    expect(status).toHaveClass("scaffold");
    expect(screen.getByText("Loading jobs…")).toHaveClass("sr-only");
    expect(status.querySelectorAll(".scaffold-line")).toHaveLength(4);
  });
});

describe("pending stylesheet", () => {
  it("grays disabled and pending controls and respects reduced motion", () => {
    const css = readFileSync(new URL("./styles.css", import.meta.url), "utf8");
    expect(css).toMatch(/button:disabled[\s\S]*opacity:\s*0\.45/);
    expect(css).toMatch(/button\.is-pending/);
    expect(css).toMatch(/\.button\.is-pending/);
    expect(css).toMatch(/grayscale\(1\)/);
    expect(css).toMatch(/@media \(prefers-reduced-motion:\s*reduce\)/);
  });
});
