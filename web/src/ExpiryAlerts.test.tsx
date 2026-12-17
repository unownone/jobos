import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { api } from "./api";
import { ExpiryAlerts } from "./ExpiryAlerts";

vi.mock("./api", () => ({ API_ORIGIN: "", apiURL: (path: string) => path, api: vi.fn() }));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
  Reflect.deleteProperty(navigator, "serviceWorker");
});

function setup(permission: NotificationPermission) {
  const requestPermission = vi.fn().mockResolvedValue(permission);
  const unsubscribe = vi.fn();
  const endpoint = "https://fcm.googleapis.com/fcm/send/test";
  const subscribe = vi.fn().mockResolvedValue({ endpoint, unsubscribe });
  const worker = { pushManager: { getSubscription: vi.fn().mockResolvedValueOnce(null).mockResolvedValue({ unsubscribe }), subscribe } };
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("Notification", { requestPermission });
  vi.stubGlobal("PushManager", class {});
  Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: {
    register: vi.fn(), ready: Promise.resolve(worker), getRegistration: vi.fn().mockResolvedValue(worker),
  } });
  vi.mocked(api).mockImplementation(async path => path === "/api/expiry-digest"
    ? {expiring: [], expired: [{id: "a", company: "Acme", title: "Analyst", expires_at: "2026-12-08T12:00:00Z"}]}
    : { enabled: false, public_key: "public" });
  const review = vi.fn();
  render(<ExpiryAlerts expanded onReview={review} />);
  return { requestPermission, subscribe, unsubscribe, endpoint, review };
}

it("groups the digest and only subscribes after permission", async () => {
  const user = userEvent.setup();
  const { requestPermission, endpoint, unsubscribe, review } = setup("granted");
  expect(await screen.findByText(/Expired in the last 3 hours · 1/)).toBeInTheDocument();
  expect(requestPermission).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Enable notifications" }));
  expect(api).toHaveBeenCalledWith("/api/expiry-alerts", {method:"PUT", body:JSON.stringify({endpoint})});
  await user.click(await screen.findByRole("button", { name: "Turn off notifications" }));
  expect(api).toHaveBeenCalledWith("/api/expiry-alerts", {method:"DELETE"});
  expect(unsubscribe).toHaveBeenCalled();
  await user.click(screen.getByText("Review all expired listings"));
  expect(review).toHaveBeenCalled();
});

it("leaves push off when permission is denied", async () => {
  const user = userEvent.setup();
  const {subscribe} = setup("denied");
  await screen.findByText(/Acme/);
  await user.click(screen.getByText("Enable notifications"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Allow notifications");
  expect(subscribe).not.toHaveBeenCalled();
});
