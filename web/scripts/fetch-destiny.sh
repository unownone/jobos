#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
archive=$(node -p 'require("./package.json").dependencies["@unownone/destiny"].slice(5)')
version=${archive#vendor/unownone-destiny-}
mkdir -p vendor
if [ ! -f "$archive" ]; then
  npm pack "@unownone/destiny@${version%.tgz}" --ignore-scripts --pack-destination vendor --registry=https://npm.pkg.github.com
fi
# Diagnostic comparison for the public registry payload. Emit names, sizes and
# hashes only; the archive contents and authentication token are never logged.
if [ "${DESTINY_PROVENANCE_ONLY:-}" = 1 ]; then
  python3 - "$archive" <<'PY'
import base64,hashlib,sys,tarfile
path = sys.argv[1]
with open(path, "rb") as f:
    print("DESTINY_ARCHIVE_SHA512 sha512-" + base64.b64encode(hashlib.file_digest(f,"sha512").digest()).decode())
with tarfile.open(path, "r:gz") as package:
    for entry in sorted(package.getmembers(), key=lambda e:e.name):
        if not entry.isfile(): continue
        with package.extractfile(entry) as f:
            print("DESTINY_FILE",entry.name,entry.size,hashlib.file_digest(f,"sha256").hexdigest())
PY
fi
# npm ci also checks the pinned integrity before extracting the package.
node - "$archive" <<'JS'
const fs = require("node:fs");
const { createHash } = require("node:crypto");
const expected = require("./package-lock.json").packages["node_modules/@unownone/destiny"].integrity;
const actual = createHash("sha512").update(fs.readFileSync(process.argv[2])).digest("base64");
if ("sha512-" + actual !== expected) throw new Error("Destiny archive does not match package-lock.json");
JS
