# syntax=docker/dockerfile:1.29

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd/ cmd/
COPY pkg/ pkg/

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    if [ "${TARGETARCH}" = "arm" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags "-s -w" -o /out/s3-proxy ./cmd/s3-proxy

FROM alpine:3.24

ENV USER=proxy
ENV UID=1000
ENV GID=1000

RUN apk add --update ca-certificates && rm -rf /var/cache/apk/* && \
    addgroup -g $GID $USER && \
    adduser -D -g "" -h "/proxy" -G "$USER" -H -u "$UID" "$USER"

WORKDIR /proxy

COPY templates/ /proxy/templates/
COPY --from=builder /out/s3-proxy /proxy/s3-proxy

USER proxy

ENTRYPOINT [ "/proxy/s3-proxy" ]
