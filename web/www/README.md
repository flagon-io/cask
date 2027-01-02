# Cask website

This is the independent Next.js App Router site for `https://cask.flagon.io`. The signed-in household app lives in [web/cask](../cask). This site needs no Cask configuration, media access, identity provider or API. Its fonts and artwork are served locally. The Discover preview uses the repository's fictional sample library.

## Development

Use the Node version in [the repository root](../../.nvmrc). From `web/www` run the following commands.

```sh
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

The build includes `public` and `.next/static` in `.next/standalone`. Run `node server.js` from that directory on a compatible host. The production server uses `PORT` (default 3000) and `HOSTNAME`.

## Container

Build from this directory. The main Cask image excludes this directory.

```sh
docker build -t cask-www:local .
docker run --rm -p 127.0.0.1:3100:3000 cask-www:local
```

Point the public hostname at this service only. Keep the household app, its API and all private volumes separate. The canonical URL and social preview base live in `src/app/layout.tsx`. Building the site does not change DNS or publish an image.

## Browser checks

After building, run these commands at the repository root. Chromium tests four viewport widths, local assets, guide links, slide controls, mobile navigation, the installation snippet and FAQ. The test uses an isolated clipboard and blocks outbound browser requests.

```sh
npm ci --prefix tools/browser
npm run --prefix tools/browser install-chromium
node tools/browser/www.mjs
```
