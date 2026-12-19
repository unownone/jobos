#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
archive=$(node -p 'require("./package.json").dependencies["@unownone/destiny"].slice(5)')
version=${archive#vendor/unownone-destiny-}
mkdir -p vendor
if [ ! -f "$archive" ]; then
  npm pack "@unownone/destiny@${version%.tgz}" --ignore-scripts --pack-destination vendor --registry=https://npm.pkg.github.com
fi
# npm ci also checks the pinned integrity before extracting the package.
node - "$archive" <<'JS'
const fs = require("node:fs");
const { createHash } = require("node:crypto");
const expected = require("./package-lock.json").packages["node_modules/@unownone/destiny"].integrity;
const actual = createHash("sha512").update(fs.readFileSync(process.argv[2])).digest("base64");
if ("sha512-" + actual !== expected) throw new Error("Destiny archive does not match package-lock.json");
JS
