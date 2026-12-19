import { strict as assert } from "node:assert";
import { chromium } from "playwright";
import { preview } from "vite";
import AxeBuilder from "@axe-core/playwright";

const job = { id: "j1", company: "Acme", title: "Senior Engineer", status: "discovered", url: "https://example.org/job", apply_url: "" };
const agents = { connections: 0, working: 0, grants: [] };
const fixtures = {
  "auth/me": { actor: "ada", user: { id: "a", display_name: "Ada Lovelace" }, role: "admin" },
  "candidate/status": { onboarded: true },
  metrics: { jobs: { total: 1, by_status: { discovered: 1 } }, agents },
  dashboard: agents,
  jobs: { jobs: [job], total: 1, matched: 1 },
  "jobs/j1": { job },
  focus: { jobs: [job], first: 10, next: 5, writable: true, admin: true },
};
const guestRoutes = ["/login", "/404"];
const routes = [...guestRoutes, "/", "/start", "/home", "/board", "/board?pipeline", "/onboarding", "/agents",
  "/admin", "/admin/users", "/admin/data", "/admin/memory", "/admin/skills", "/admin/loops"];
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
const server = await preview({ preview: { host: "127.0.0.1", port: 0 } });
const issues = [];
try {
  const context = await browser.newContext({ reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.on("pageerror", error => issues.push(error.message));
  await page.route("**/api/auth/firebase", r => r.fulfill({ json: { enabled: false } }));
  for (const width of [360, 768, 1280]) {
    await page.setViewportSize({ width, height: 850 });
    for (const path of ["", "start"]) {
      await page.route("**/api/auth/me", r => r.fulfill({ status: 401, json: {} }));
      await page.goto(server.resolvedUrls.local[0] + path);
      await page.waitForURL(url => url.pathname === "/login" && url.searchParams.get("next") === "/home");
      await page.unroute("**/api/auth/me");
    }
    for (const route of routes) {
      const label = width + " " + route;
      await page.route("**/api/**", request => {
        const path = new URL(request.request().url()).pathname.slice(5);
        const guest = path === "auth/me" && guestRoutes.includes(route);
        return request.fulfill({ status: guest ? 401 : 200, json: fixtures[path] ?? {} });
      });
      await page.goto(server.resolvedUrls.local[0] + route.slice(1));
      if (route === "/" || route === "/start") {
        await page.waitForURL("**/home");
        await page.locator('nav a[href="/home"][aria-current="page"]').first().waitFor();
      }
      await page.locator('img[src="/jobos.svg"]').first().evaluate(img => img.decode());
      await page.locator("#root [aria-busy=true]").first().waitFor({ state: "hidden" });
      const result = await page.evaluate(() => ({
        width: document.documentElement.scrollWidth,
        primary: getComputedStyle(document.body).getPropertyValue("--primary"),
        raw: document.querySelectorAll("#root :is(button,input,textarea,select):not([data-slot])").length,
        logo: document.querySelector('img[src="/jobos.svg"]').naturalWidth,
      }));
      assert.ok(result.primary && result.logo, label);
      assert.equal(result.width, width, label);
      assert.equal(result.raw, 0, label);
      if (width === 360) {
        const scan = await new AxeBuilder({ page }).withRules(["color-contrast", "button-name", "label", "link-name"]).analyze();
        for (const violation of scan.violations) {
          for (const node of violation.nodes) issues.push([label, violation.id, node.target, node.failureSummary].join(" "));
        }
      }
      if (route === "/home") {
        const trigger = page.getByRole("button", { name: "Appearance" });
        const choose = name => page.getByRole("button", { name, exact: true }).click();
        await trigger.click();
        await choose("Orchid");
        await choose("Dark");
        await choose("Compact");
        await page.reload();
        await page.locator('body.dark[data-scheme="orchid"][data-density="compact"]').waitFor();
        await trigger.click();
        await choose("Paper");
        await choose("System");
        await choose("Reset to defaults");
        await page.locator('body:not(.dark)[data-scheme="grove"][data-density="comfortable"]').waitFor();
        await page.keyboard.press("Escape");
      }
      if (route === "/board") {
        const row = page.getByRole("row", { name: "Open Acme, Senior Engineer" });
        assert.equal(await row.getByRole("button").count(), 0);
        await row.getByRole("checkbox").check();
        assert.equal(await page.getByRole("dialog").count(), 0);
        await row.getByText("Senior Engineer").click();
        await page.getByRole("dialog").waitFor();
        await page.keyboard.press("Escape");
        await page.getByRole("dialog").waitFor({ state: "hidden" });
        await page.locator(".fx-openable:focus").waitFor();
        await page.keyboard.press("Space");
        await page.getByRole("dialog").waitFor();
        await page.getByRole("button", { name: "Close", exact: true }).click();
        assert.ok(await row.getByRole("checkbox").isChecked());
      }
      if (route === "/board?pipeline") {
        const row = page.locator(".job-table tbody tr").first();
        await row.focus();
        await page.keyboard.press("Enter");
        await page.locator('[role="dialog"]:focus-within').waitFor();
        await page.keyboard.press("Escape");
        await page.getByRole("dialog").waitFor({ state: "hidden" });
        await page.locator(".job-table tr:focus").waitFor();
      }
      await page.unroute("**/api/**");
    }
  }
  assert.deepEqual(issues, []);
  console.log("Destiny checks passed on", routes.length, "routes at three widths.");
} finally {
  await browser.close();
  server.httpServer.close();
}
