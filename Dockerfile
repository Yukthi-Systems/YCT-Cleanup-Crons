# Build from the repository root:
#   docker build --build-arg VERSION=$(cat VERSION) -t yct-cleanup-crons .

ARG VERSION=dev

# ---- build ----
FROM golang:1.25-alpine AS builder

ARG VERSION
WORKDIR /src

# Download modules first so they are cached between builds.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/yct-cleanup-crons ./cmd/yct-cleanup-crons

# ---- runtime ----
FROM alpine:3.22

ARG VERSION
LABEL org.opencontainers.image.title="yct-cleanup-crons" \
      org.opencontainers.image.description="Scheduled cleanup and status jobs for the Yukthi Chat PostgreSQL database" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.licenses="GPL-3.0-only" \
      org.opencontainers.image.source="https://github.com/Yukthi-Systems/YCT-Cleanup-Crons" \
      org.opencontainers.image.vendor="Yukthi Systems Private Limited"

RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 app

COPY --from=builder /out/yct-cleanup-crons /usr/local/bin/yct-cleanup-crons

# Run the retention job daily at 04:00 in TZ. Override at runtime.
ENV CLEANUP_AT=04:00 \
    TZ=UTC

USER app

ENTRYPOINT ["/usr/local/bin/yct-cleanup-crons"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD pgrep -f yct-cleanup-crons > /dev/null || exit 1
