FROM alpine:latest

RUN apk --no-cache add su-exec

COPY alpine-entrypoint/entrypoint.sh /entrypoint
COPY alpine-entrypoint/entrypoint-override.sh /entrypoint-override

ENTRYPOINT ["/entrypoint"]
