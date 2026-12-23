const URL_PROPERTY_KEYS = [
  "$current_url",
  "$referrer",
  "$initial_current_url",
  "$initial_referrer",
  "$pathname",
  "$session_entry_url",
  "$session_entry_referrer",
  "$session_entry_pathname",
] as const;

export function stripUrlQueryAndHash(value: unknown): unknown {
  if (typeof value !== "string" || value === "") return value;
  try {
    const url = new URL(value, "https://jobs.ikr.one");
    url.search = "";
    url.hash = "";
    if (value.startsWith("/")) return url.pathname;
    return url.toString();
  } catch {
    return value.split("?")[0]?.split("#")[0] ?? value;
  }
}

export function sanitizeAnalyticsProperties(
  properties: Record<string, unknown> | undefined,
): Record<string, unknown> | undefined {
  if (!properties) return properties;
  const next = { ...properties };
  for (const key of URL_PROPERTY_KEYS) {
    if (key in next) next[key] = stripUrlQueryAndHash(next[key]);
  }
  for (const [key, value] of Object.entries(next)) {
    if (typeof value === "string" && looksLikeEmail(value)) {
      next[key] = "[redacted]";
    }
  }
  return next;
}

function looksLikeEmail(value: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value.trim());
}
