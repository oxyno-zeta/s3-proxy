# syntax=docker/dockerfile:1.29

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24 AS builder

ARG BUILDPLATFORM
RUN --mount=type=cache,id=apk-$BUILDPLATFORM,target=/etc/apk/cache,sharing=locked \
    apk add --update-cache git

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd/ cmd/
COPY pkg/ pkg/

ARG VERSION=""
ARG GIT_COMMIT=""
ARG SOURCE_DATE_EPOCH=""
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

RUN --mount=type=bind,target=/ctx \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    git() { command git -c safe.directory=/ctx -C /ctx "$@"; }; \
    if git rev-parse --git-dir >/dev/null 2>&1; then \
      : "${VERSION:=$(git describe --tags --exact-match 2>/dev/null || true)}"; \
      : "${GIT_COMMIT:=$(git rev-parse --short HEAD)}"; \
      : "${SOURCE_DATE_EPOCH:=$(git log -1 --format=%ct)}"; \
    fi; \
    version="$(go list ./pkg/s3-proxy/version)"; \
    build_date="$(date -u ${SOURCE_DATE_EPOCH:+-d "@${SOURCE_DATE_EPOCH}"} +%Y-%m-%dT%H:%M:%SZ)"; \
    ldflags="-s -w -X ${version}.Version=${VERSION} -X ${version}.GitCommit=${GIT_COMMIT} -X ${version}.BuildDate=${build_date}"; \
    if [ -n "${VERSION}" ]; then ldflags="${ldflags} -X ${version}.Metadata="; fi; \
    if [ "${TARGETARCH}" = "arm" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags "${ldflags}" -o /out/s3-proxy ./cmd/s3-proxy

FROM alpine:3.24

LABEL org.opencontainers.image.title="s3-proxy" \
      org.opencontainers.image.source="https://github.com/oxyno-zeta/s3-proxy" \
      org.opencontainers.image.licenses="Apache-2.0"

ENV USER=proxy
ENV UID=1000
ENV GID=1000

ARG TARGETPLATFORM
RUN --mount=type=cache,id=apk-$TARGETPLATFORM,target=/etc/apk/cache,sharing=locked \
    apk add --update-cache ca-certificates && \
    addgroup -g $GID $USER && \
    adduser -D -g "" -h "/proxy" -G "$USER" -H -u "$UID" "$USER" && \
    install -d -o "$UID" -g "$GID" /proxy

WORKDIR /proxy

COPY --chown=$UID:$GID templates/ /proxy/templates/
COPY --from=builder /out/s3-proxy /proxy/s3-proxy

USER proxy

EXPOSE 8080 9090

ENTRYPOINT [ "/proxy/s3-proxy" ]
