# Cask website

This is the independent Next.js App Router site for `https://cask.flagon.io`. The signed-in household app lives in [web/cask](../cask). This site needs no Cask configuration, media access, identity provider or API. Its fonts and artwork are served locally. The Discover preview uses the repository's fictional sample library.

## Development

Use Node 24 as pinned in [this site's .nvmrc](.nvmrc). The Docker build, production container and website CI use the same version. From `web/www` run the following commands.

```sh
nvm use
npm ci
npm run dev
```

Open [localhost:3100](http://localhost:3100). To test the production build, stop the development server and run the following commands.

```sh
npm run lint
npm run typecheck
npm run build
npm start
```

Oxlint checks React and Next.js code. TypeScript 7 checks the application and generated route types. The build renders `/share.png` locally from the hero and barrel icon for Open Graph and X. Flagon's mark is served locally and its corporate links open on www.flagon.io.

The build includes `public` and `.next/static` in `.next/standalone`. Run `node server.js` from that directory on a compatible host. The production server uses `PORT` (default 3000) and `HOSTNAME`.

## Container

Build from this directory. The main Cask image excludes this directory.

```sh
docker build -t cask-www:local .
docker run --rm -p 127.0.0.1:3100:3000 cask-www:local
```

Point the public hostname at this service only. Keep the household app, its API and all private volumes separate. The canonical URL and social preview base live in `src/app/layout.tsx`. Building the site does not change DNS or publish an image.

## Browser checks

After building, install the browser tools at the repository root using [the repository's Node version](../../.nvmrc). Run the website test from the root with the site's Node 24 runtime. It checks social metadata, the PNG dimensions, Flagon links, four viewport widths, local assets, guide links, slide rotation and controls, mobile navigation, light and dark themes, the installation snippet and FAQ. The test uses an isolated clipboard and blocks outbound browser requests.

```sh
nvm use
npm ci --prefix tools/browser
npm run --prefix tools/browser install-chromium
nvm use "$(cat web/www/.nvmrc)"
node tools/browser/www.mjs
```
