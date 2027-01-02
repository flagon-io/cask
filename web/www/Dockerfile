FROM node:24.24.0-bookworm-slim AS build
WORKDIR /site
ENV NEXT_TELEMETRY_DISABLED=1
COPY package*.json ./
RUN npm ci --no-audit --no-fund
COPY src ./src
COPY public ./public
COPY next.config.ts tsconfig.json bundle.mjs ./
RUN npm run build

FROM node:24.24.0-bookworm-slim
WORKDIR /site
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
COPY --from=build --chown=node:node /site/.next/standalone/ ./
USER node
EXPOSE 3000
CMD ["node", "server.js"]
