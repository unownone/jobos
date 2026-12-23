export const SITE_SECTIONS = [
  "landing",
  "dashboard",
  "jobs",
  "agents",
  "loops",
  "profile",
  "settings",
  "auth",
  "other",
] as const;

export type SiteSection = (typeof SITE_SECTIONS)[number];

export type AnalyticsEnvironment = "production" | "preview" | "development";

export function normalizePathname(pathname: string): string {
  const raw = pathname.trim() || "/";
  const withoutQuery = raw.split("?")[0]?.split("#")[0] ?? "/";
  if (withoutQuery.length > 1 && withoutQuery.endsWith("/")) {
    return withoutQuery.slice(0, -1);
  }
  const path = withoutQuery.startsWith("/") ? withoutQuery : `/${withoutQuery}`;
  return path.toLowerCase();
}

export function isRedirectOnlyPath(pathname: string): boolean {
  const path = normalizePathname(pathname);
  return path === "/" || path === "/start" || path === "/loops";
}

export function getSiteSection(pathname: string): SiteSection {
  const path = normalizePathname(pathname);
  if (path === "/" || path === "/start") return "landing";
  if (path === "/home") return "dashboard";
  if (path === "/board" || path.startsWith("/board/")) return "jobs";
  if (path === "/agents" || path.startsWith("/agents/")) return "agents";
  if (path === "/loops" || path === "/admin/loops" || path.startsWith("/admin/loops/")) return "loops";
  if (
    path === "/profile" ||
    path === "/onboarding" ||
    path.startsWith("/profile/") ||
    path.startsWith("/onboarding/")
  ) {
    return "profile";
  }
  if (path === "/login" || path === "/signin" || path === "/admin/signup") return "auth";
  if (path === "/admin" || path.startsWith("/admin/")) return "settings";
  return "other";
}

export function getAnalyticsEnvironment(hostname: string): AnalyticsEnvironment {
  const host = hostname.trim().toLowerCase().replace(/\.$/, "");
  if (host === "localhost" || host === "127.0.0.1" || host === "::1" || host === "[::1]") {
    return "development";
  }
  if (host === "jobs.ikr.one") return "production";
  return "preview";
}
