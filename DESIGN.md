# jobOS and Destiny

The React client uses [Destiny](https://github.com/unownone/destiny) 1.2.0. Grove light is the default. The Appearance menu saves scheme, mode and density locally. The theme lives on the body so dialogs and portals inherit the same tokens. Import the package stylesheet once in `web/src/main.tsx`. Keep layout and domain-specific styles in the client.

## Components and identity

- Use the jobOS beetle mark in `web/public/jobos.svg` for the favicon, application header and sign-in. Pair it with the jobOS wordmark. Keep the beetle as an illustration.
- Use Destiny Button, including its outline and link variants. PendingButton adds request state. Use Input, Textarea, NativeSelect, Label, Badge, Alert, Skeleton and Card where their semantics fit.
- Use the paired primary and primary-foreground tokens for filled actions. Use signal for expiring work, destructive for errors and text alongside all status colors. Preserve Google's identity on its sign-in control.
- Keep multi-action job rows in a semantic table. Enter and Space open details, Escape closes them and focus returns to the row. Keep horizontal scrolling inside dense tables and graphs.
- Preserve the accessible name, submit behavior and pending state when changing a control. Keep app state and API requests independent of the theme.

## Building jobOS

The package is private. A fresh checkout needs read access to the unownone Destiny package before building the SPA or either Docker image. Authenticate with GitHub Packages using a read-only package token and npm login. Never commit the token or the archive.

```sh
npm login --scope=@unownone --auth-type=legacy --registry=https://npm.pkg.github.com
sh web/scripts/fetch-destiny.sh
cd web
npm ci
npm run build
npm test
npx playwright install chromium
npm run test:destiny
```

The fetch script verifies the archive against package-lock.json. Docker builds copy the verified archive into the build stage. Grant unownone/jobos read access under the package's Actions settings. Other builders need the same archive in web/vendor before invoking Docker. Cloud Build uses a read-only GitHub Packages token from Secret Manager named destiny-packages-read. Grant the build service account access to that secret alone for this step.

For a source build, check out the tagged Destiny release (v1.2.0 at fbd2bcac8b0f782fff1ff019690a8bc1c6d96280c2d5216cd3ace351e2d0ae6e). With Node 24 and npm 11, run `npm ci` and `npm pack` there, then place the tarball in web/vendor and run the fetch script to verify its integrity. When upgrading, update the package, lockfile, mark and this reference together.

## Verification

The browser check runs against the production build with API fixtures. It checks 15 routes at 360, 768 and 1280 CSS pixels for page overflow, the loaded mark, theme tokens and unwrapped form controls. It exercises keyboard selection and focus return in the pipeline and checks mobile contrast, labels and accessible names with axe. Set CHROMIUM_PATH to use a system browser. Live authentication, mutations and API integration require a separate Hub environment.
