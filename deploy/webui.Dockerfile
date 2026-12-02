FROM node:22-bookworm-slim AS build
WORKDIR /src
RUN corepack enable && corepack prepare pnpm@9.15.0 --activate
COPY upstream/twilight/webui/package.json upstream/twilight/webui/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY upstream/twilight/webui/ ./
ENV NEXT_TELEMETRY_DISABLED=1
RUN node --test scripts/test-locale-consistency.cjs scripts/test-invite-api.cjs scripts/test-money.cjs scripts/test-commerce-images.cjs scripts/test-csp.cjs scripts/test-member-viewing.cjs scripts/test-email-send-error.cjs scripts/test-admin-intent.cjs && pnpm typecheck && pnpm build
FROM node:22-bookworm-slim
WORKDIR /app
COPY --from=build --chown=node:node /src/.next/standalone ./
COPY --from=build --chown=node:node /src/.next/static ./.next/static
COPY --from=build --chown=node:node /src/public ./public
USER node
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
CMD ["node","server.js"]
