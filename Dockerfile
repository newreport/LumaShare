# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.27

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS engine-build

ARG TARGETOS
ARG TARGETARCH

RUN apk add --no-cache ca-certificates git
WORKDIR /src/third_party/goshs

COPY third_party/goshs/go.mod third_party/goshs/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY third_party/goshs/ ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/goshs .

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS app-build

ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src

COPY go.mod ./
COPY *.go ./
COPY web ./web

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X main.appVersion=${VERSION}" \
    -o /out/lumashare .

FROM alpine:3.22

ARG VERSION=dev
ARG BUILD_DATE
ARG VCS_REF

LABEL org.opencontainers.image.title="LumaShare" \
      org.opencontainers.image.description="LAN file sharing over HTTP, WebDAV, FTP and SMB" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.revision="${VCS_REF}" \
      org.opencontainers.image.source="https://github.com/newreport/LumaShare" \
      org.opencontainers.image.licenses="MIT"

RUN apk add --no-cache ca-certificates tzdata \
    && mkdir -p /app/bin /app/data/logs /share

WORKDIR /app

COPY --from=engine-build /out/goshs /app/bin/goshs
COPY --from=app-build /out/lumashare /app/lumashare
COPY LICENSE THIRD_PARTY_NOTICES.md /app/
COPY docker/entrypoint.sh /usr/local/bin/lumashare-entrypoint
COPY docker/healthcheck.sh /usr/local/bin/lumashare-healthcheck

RUN chmod +x /app/lumashare /app/bin/goshs \
    /usr/local/bin/lumashare-entrypoint \
    /usr/local/bin/lumashare-healthcheck

ENV TZ=Asia/Shanghai \
    LUMASHARE_ROOT=/share \
    LUMASHARE_AUTO_START=true \
    LUMASHARE_AUTH_ENABLED=true \
    LUMASHARE_USERNAME=luma \
    LUMASHARE_SMB_SHARE=LumaShare \
    LUMASHARE_SMB_WORKGROUP=WORKGROUP \
    LUMASHARE_FTP_PASSIVE_PORTS=30000-30009

VOLUME ["/share", "/app/data"]

EXPOSE 7788 8088 8089 2121 1445 30000-30009

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/local/bin/lumashare-healthcheck"]

STOPSIGNAL SIGTERM

ENTRYPOINT ["/usr/local/bin/lumashare-entrypoint"]
