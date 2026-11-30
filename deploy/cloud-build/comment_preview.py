#!/usr/bin/env python3
"""Post the Cloud Run preview tag URL on the GitHub pull request."""

from __future__ import annotations

import json
import os
import sys
import urllib.error
import urllib.request


def main() -> int:
    pr = os.environ.get("PR_NUMBER", "").strip()
    repo = os.environ.get("GITHUB_REPO", "").strip()
    token = os.environ.get("GITHUB_TOKEN", "").strip()
    if not pr or pr == "0" or not repo or not token:
        print("PR_NUMBER, GITHUB_REPO, and GITHUB_TOKEN are required", file=sys.stderr)
        return 1
    with open("/workspace/preview-service.json", encoding="utf-8") as f:
        svc = json.load(f)
    url = None
    for t in svc.get("status", {}).get("traffic", []) or []:
        if t.get("tag") == f"pr-{pr}":
            url = t.get("url")
            break
    if not url:
        print(f"no traffic tag pr-{pr} on preview service", file=sys.stderr)
        return 1
    with open("/workspace/preview-url", "w", encoding="utf-8") as f:
        f.write(url)
    body = json.dumps({"body": f"Preview: {url}"}).encode()
    req = urllib.request.Request(
        f"https://api.github.com/repos/{repo}/issues/{pr}/comments",
        data=body,
        method="POST",
        headers={
            "Authorization": f"Bearer {token}",
            "Accept": "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
            "User-Agent": "jobos-cloudbuild",
        },
    )
    try:
        with urllib.request.urlopen(req) as resp:
            print(resp.status, url)
    except urllib.error.HTTPError as e:
        print(e.read().decode(), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
