# jobOS and Destiny

The React client uses [Destiny](https://github.com/unownone/destiny) 1.3.0. Grove light is the default. The Appearance menu saves scheme, mode and density locally. The theme lives on the body so dialogs and portals inherit the same tokens. Import the package stylesheet once in `web/src/main.tsx`. Keep layout and domain-specific styles in the client.

## Components and identity

- Use the jobOS beetle mark in `web/public/jobos.svg` for the favicon, application header and sign-in. Pair it with the jobOS wordmark. Keep the beetle as an illustration.
- Use Destiny Button, including its outline and link variants. PendingButton adds request state. Use Input, Textarea, NativeSelect, Label, Badge, Alert, Skeleton and Card where their semantics fit.
- Use the paired primary and primary-foreground tokens for filled actions. Use signal for expiring work, destructive for errors and text alongside all status colors. Preserve Google's identity on its sign-in control.
- Keep multi-action job rows in a semantic table. Enter and Space open details, Escape closes them and focus returns to the row. Keep horizontal scrolling inside dense tables and graphs.
- Preserve the accessible name, submit behavior and pending state when changing a control. Keep app state and API requests independent of the theme.

## Building jobOS

A clean checkout builds the SPA and both images using the pinned public Destiny source and checks the resulting package against the pinned npm lockfile. No GitHub Packages login is needed by JobOS builders. The generated archive remains gitignored.

```sh
sh web/scripts/fetch-destiny.sh
cd web
npm ci
npm run build
npm test
npx playwright install chromium
npm run test:destiny
```

The fetch script checks the public source archive against its pinned SHA-256 and uses Node 24.24.0 and npm 11.21.3 to build a deterministic npm archive. It requires the SHA-512 in `web/package-lock.json` before installing it. Both Dockerfiles use the same source builder; their build contexts do not need a generated `web/vendor` directory or a Secret Manager binding for Destiny.

Release audit: the old 1.2.0 lockfile mismatch was caused by npm archive file modes, not different content. The published package and the reviewed archive had identical paths, sizes and SHA-256 digests across all 137 files. Version 1.3.0 is an intentional upgrade, built from its immutable tag and checked against the official GitHub Packages artifact before updating the lockfile.

For a source build, check out the tagged Destiny release (v1.3.0 at 74c51b9a658e104671765032e8ec1187c2d1781704d4ed0bea6a2434757719ad). With Node 24 and npm 11, run `npm ci` and `npm pack` there, then compare the file manifest with the published package before changing the pin. When upgrading, update the source and payload pins with the lockfile and test the application against that release; never repin from a registry mismatch alone.

## Verification

The browser check runs against the production build with API fixtures. It checks 15 routes at 360, 768 and 1280 CSS pixels for page overflow, the loaded mark, theme tokens and unwrapped form controls. It exercises keyboard selection and focus return in the pipeline and checks mobile contrast, labels and accessible names with axe. Set CHROMIUM_PATH to use a system browser. Live authentication, mutations and API integration require a separate Hub environment.
