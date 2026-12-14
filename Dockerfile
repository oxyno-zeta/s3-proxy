FROM alpine:3.24

ENV USER=proxy
ENV UID=1000
ENV GID=1000

RUN apk add --update ca-certificates && rm -rf /var/cache/apk/* && \
    addgroup -g $GID $USER && \
    adduser -D -g "" -h "/proxy" -G "$USER" -H -u "$UID" "$USER" && \
    install -d -o "$UID" -g "$GID" /proxy

WORKDIR /proxy

COPY --chown=1000:1000 s3-proxy /proxy/s3-proxy
COPY --chown=1000:1000 templates/ /proxy/templates/

USER proxy

ENTRYPOINT [ "/proxy/s3-proxy" ]
