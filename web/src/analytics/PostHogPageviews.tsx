import { useLayoutEffect } from "react";
import { useLocation } from "react-router-dom";
import { syncAnalyticsRoute } from "./posthog";

export function PostHogPageviews() {
  const { pathname, search } = useLocation();
  useLayoutEffect(() => {
    syncAnalyticsRoute(pathname, search);
  }, [pathname, search]);
  return null;
}
