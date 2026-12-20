# quick-share: one image holding the Go server with the Vue frontend embedded.
#   stage 1  node    builds (and tests) the frontend
#   stage 2  golang  tests the backend and builds one static binary with the frontend inside
#   stage 3  scratch just the binary, CA certificates and the /data folders; runs as UID 10001
#
# Build:  docker build -t quick-share .
# RUN_TESTS=false skips the test runs (CI runs them once before the multi-platform build).

ARG RUN_TESTS=true

FROM node:22-alpine AS frontend
ARG RUN_TESTS
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN if [ "$RUN_TESTS" = "true" ]; then npm test; fi && npm run build

FROM golang:1.27-alpine AS backend
ARG RUN_TESTS
RUN apk add --no-cache gcc musl-dev ca-certificates
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/root/go/pkg/mod go mod download
COPY backend/ ./
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    if [ "$RUN_TESTS" = "true" ]; then go vet ./... && go test ./...; fi
COPY --from=frontend /src/dist/ ./web/dist/
# CGO (for SQLite) linked statically, so the binary runs on scratch
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath \
      -tags 'sqlite_omit_load_extension osusergo netgo' \
      -ldflags "-s -w -linkmode external -extldflags '-static'" \
      -o /out/quickshare ./cmd/quickshare \
 && mkdir -p /out/data/db /out/data/files /out/data/logs

FROM scratch
COPY --from=backend /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend /out/quickshare /quickshare
# Named volumes mounted here start with this owner, so the non-root user can write to them.
COPY --from=backend --chown=10001:10001 /out/data /data
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/quickshare", "healthcheck"]
ENTRYPOINT ["/quickshare"]
