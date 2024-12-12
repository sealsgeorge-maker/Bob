ARG ALPINE_CI_IMAGE
ARG GO_CI_ALPINE_IMAGE

FROM $GO_CI_ALPINE_IMAGE AS builder

WORKDIR /build

RUN GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /build/bin/test2json -ldflags="-s -w" cmd/test2json
RUN GOBIN=/build/bin go install gotest.tools/gotestsum@latest

FROM $ALPINE_CI_IMAGE

COPY --from=builder /build/bin/test2json /usr/local/bin/test2json
COPY --from=builder /build/bin/gotestsum /usr/local/bin/gotestsum

RUN command -v test2json
RUN command -v gotestsum

