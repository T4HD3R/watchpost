# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-alpine AS web-builder
WORKDIR /src

RUN npm install -g pnpm@12

COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
RUN pnpm --dir web install --frozen-lockfile

COPY web/ ./web/
RUN pnpm --dir web build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder
WORKDIR /src

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=1.0.0

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY skills/ ./skills/
COPY --from=web-builder /src/internal/webui/dist ./internal/webui/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X github.com/T4HD3R/watchpost/internal/app.Version=${VERSION}" \
    -o /out/watchpost ./cmd/watchpost

FROM alpine:3.24

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 10001 -S watchpost \
    && adduser -u 10001 -S -G watchpost -H -D watchpost \
    && mkdir -p /data /watch \
    && chown -R 10001:10001 /data /watch

COPY --from=go-builder /out/watchpost /usr/local/bin/watchpost

ENV WATCHPOST_ENVIRONMENT=production \
    WATCHPOST_HTTP_ADDR=0.0.0.0:8080 \
    WATCHPOST_DATA_DIR=/data \
    WATCHPOST_WATCH_ROOTS=/watch

VOLUME ["/data", "/watch"]
EXPOSE 8080

USER 10001:10001

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["sh", "-c", "wget -q -O /dev/null \"http://127.0.0.1:${WATCHPOST_HTTP_ADDR##*:}/healthz\" || exit 1"]

ENTRYPOINT ["/usr/local/bin/watchpost"]
CMD ["serve"]
