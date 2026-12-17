FROM golang:1.22-bookworm AS build
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
COPY server/third_party ./third_party
RUN for i in 1 2 3; do go mod download && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done
COPY server/ ./
RUN CGO_ENABLED=0 go build -o /hub ./cmd/hub

FROM debian:bookworm-slim
RUN for i in 1 2 3; do apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done \
  && rm -rf /var/lib/apt/lists/* \
  && useradd --system --no-create-home --uid 10001 jobos
COPY --from=build /hub /usr/local/bin/hub
COPY --chown=jobos:jobos AGENTS.md llms.txt agents.txt /opt/jobos/
COPY --chown=jobos:jobos docs /opt/jobos/docs
COPY --chown=jobos:jobos skills /opt/jobos/skills
COPY --chown=jobos:jobos mcp /opt/jobos/mcp
COPY --chown=jobos:jobos scripts /opt/jobos/scripts
COPY --chown=jobos:jobos handoffs /opt/jobos/handoffs
USER jobos
ENV HUB_ADDR=:8080 \
    HUB_REPO_ROOT=/opt/jobos
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["curl", "-fsS", "http://127.0.0.1:8080/health"]
ENTRYPOINT ["/usr/local/bin/hub"]
