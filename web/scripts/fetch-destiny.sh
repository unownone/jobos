#!/bin/sh
# Rebuild the reviewed package from its public, pinned source if absent.
# Both a pre-existing archive and a fresh build must match the npm lockfile.
set -eu
cd "$(dirname "$0")/.."
archive=vendor/unownone-destiny-1.2.0.tgz
commit=fbd2bcac8b0f782fff1ff019690a8bc1c6d96280c2d5216cd3ace351e2d0ae6e
source_sha256=daf4c14ac4b27e66ccb401522da620961c17e8847fbd9e8b87f622063c60965d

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
console.log("Verified reviewed Destiny archive against package-lock.json");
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
  umask 077
  npm ci --registry=https://registry.npmjs.org/ --no-audit --no-fund
  npm run lib
  # The reviewed npm archive used 0600 regular members. Git checkouts and
  # source exports can give the static files different modes, so normalize them.
  chmod 600 README.md NOTICE package.json
  find dist -type f -exec chmod 600 {} +
  npm pack --ignore-scripts --pack-destination "$tmp"
)
verify "$tmp/unownone-destiny-1.2.0.tgz"
mkdir -p vendor
cp "$tmp/unownone-destiny-1.2.0.tgz" "$archive"
