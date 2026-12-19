#!/bin/sh
# Rebuild the pinned package from its public, pinned source if absent.
# Both a pre-existing archive and a fresh build must match the npm lockfile.
set -eu
cd "$(dirname "$0")/.."
archive=vendor/unownone-destiny-1.3.1.tgz
commit=a8fa68b027f66ce34a8cf9679ac73a6fb56a04ac8c3a9f577e67081f78348130
source_sha256=4b0f59b7f7c833b31dc8fff1a785a4262ad66601c75a6bbf1b0205effb962597

verify() {
  node - "$archive" "$1" <<'JS'
const fs = require("node:fs");
const { createHash } = require("node:crypto");
const manifest = require("./package.json");
const lock = require("./package-lock.json");
const dependency = "@unownone/destiny";
const expected = "file:" + process.argv[2];
const entry = lock.packages["node_modules/" + dependency];
if (manifest.dependencies[dependency] !== expected ||
    lock.packages[""].dependencies[dependency] !== expected || entry?.resolved !== expected ||
    !/^sha512-[A-Za-z0-9+/]{86}==$/.test(entry.integrity)) {
  throw new Error("Destiny archive path or integrity is not consistently pinned");
}
const actual = "sha512-" + createHash("sha512").update(fs.readFileSync(process.argv[3])).digest("base64");
if (actual !== entry.integrity) throw new Error("Built Destiny archive does not match package-lock.json: " + actual);
console.log("Verified Destiny archive against package-lock.json");
JS
}

if [ -f "$archive" ]; then
  verify "$archive"
  exit 0
fi
if [ "$(node -p 'process.versions.node')" != 24.24.0 ] || [ "$(npm --version)" != 11.21.3 ]; then
  echo "Rebuilding Destiny requires Node 24.24.0 and npm 11.21.3; use the Docker builder or the same toolchain." >&2
  exit 1
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
mkdir -p "$tmp/source"
node - "$commit" "$source_sha256" "$tmp/source.tgz" <<'JS'
const fs = require("node:fs");
const { createHash } = require("node:crypto");
const [commit, expected, destination] = process.argv.slice(2);
(async () => {
  const response = await fetch("https://codeload.github.com/unownone/destiny/tar.gz/" + commit, {
    redirect: "error", signal: AbortSignal.timeout(60000),
  });
  if (!response.ok) throw new Error("Destiny source download failed: " + response.status);
  const source = Buffer.from(await response.arrayBuffer());
  if (createHash("sha256").update(source).digest("hex") !== expected)
    throw new Error("Destiny source archive digest mismatch");
  fs.writeFileSync(destination, source);
})().catch((error) => { console.error(error.message); process.exitCode = 1; });
JS
tar -xzf "$tmp/source.tgz" -C "$tmp/source" --strip-components=1
(
  cd "$tmp/source"
  umask 022
  npm ci --registry=https://registry.npmjs.org/ --no-audit --no-fund
  npm run lib
  # Match the upstream publish job's package file modes across build contexts.
  chmod 644 README.md NOTICE package.json audit-ui.mjs
  find dist -type f -exec chmod 644 {} +
  npm pack --ignore-scripts --pack-destination "$tmp"
)
verify "$tmp/unownone-destiny-1.3.1.tgz"
mkdir -p vendor
cp "$tmp/unownone-destiny-1.3.1.tgz" "$archive"
