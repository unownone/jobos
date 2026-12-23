# One container for hosts that take a single Dockerfile (Coolify, Railway, docker run).
# Compose still runs this image as the legacy `hub` service on port 8787.
# Split api+web layout: docker-compose.split.yml
FROM node:24.24.0-bookworm-slim AS destiny
WORKDIR /destiny
COPY web/package.json web/package-lock.json ./
COPY web/scripts/fetch-destiny.sh ./scripts/fetch-destiny.sh
RUN sh scripts/fetch-destiny.sh

FROM node:22-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json ./
COPY --from=destiny /destiny/vendor/ ./vendor/
RUN for i in 1 2 3; do npm ci && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done
COPY web/ ./
ARG VITE_POSTHOG_KEY=
ARG VITE_POSTHOG_HOST=
ARG VITE_POSTHOG_SESSION_RECORDING=
ENV VITE_POSTHOG_KEY=$VITE_POSTHOG_KEY \
    VITE_POSTHOG_HOST=$VITE_POSTHOG_HOST \
    VITE_POSTHOG_SESSION_RECORDING=$VITE_POSTHOG_SESSION_RECORDING
RUN npm run build

FROM golang:1.22-bookworm AS build
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
COPY server/third_party ./third_party
RUN for i in 1 2 3; do go mod download && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done
COPY server/ ./
RUN CGO_ENABLED=0 go build -o /hub ./cmd/hub

FROM debian:bookworm-slim
RUN for i in 1 2 3; do apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done \
  && rm -rf /var/lib/apt/lists/*
COPY --from=build /hub /usr/local/bin/hub
COPY --from=web /src/dist /opt/jobos/web
COPY AGENTS.md llms.txt agents.txt /opt/jobos/
COPY docs /opt/jobos/docs
COPY skills /opt/jobos/skills
COPY mcp /opt/jobos/mcp
COPY scripts /opt/jobos/scripts
COPY handoffs /opt/jobos/handoffs
COPY scripts/hub_healthcheck.sh /usr/local/bin/hub-healthcheck
RUN chmod +x /usr/local/bin/hub-healthcheck
# Legacy Coolify/host compose publishes 8787. Railway/Render inject PORT and win.
ENV HUB_REPO_ROOT=/opt/jobos \
    HUB_WEB_ROOT=/opt/jobos/web \
    BOARD_HOST=0.0.0.0 \
    BOARD_PORT=8787
EXPOSE 8787
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=12 \
  CMD ["/usr/local/bin/hub-healthcheck"]
ENTRYPOINT ["/usr/local/bin/hub"]
