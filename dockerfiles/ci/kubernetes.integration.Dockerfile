ARG GO_CI_ALPINE_IMAGE
ARG ALPINE_CI_IMAGE

FROM $GO_CI_ALPINE_IMAGE AS builder

WORKDIR /build

RUN apk add --no-cache git

RUN GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /build/test2json -ldflags="-s -w" cmd/test2json
RUN GOBIN=/build go install gotest.tools/gotestsum@latest
RUN GOBIN=/build go install github.com/magefile/mage@latest

FROM $ALPINE_CI_IMAGE

# Install kubectl
ARG KUBECTL_VERSION
RUN wget -q https://storage.googleapis.com/kubernetes-release/release/v${KUBECTL_VERSION}/bin/linux/amd64/kubectl -O /usr/local/bin/kubectl && \
    chmod +x /usr/local/bin/kubectl \

COPY --from=builder /build/test2json /usr/local/bin/test2json
COPY --from=builder /build/gotestsum /usr/local/bin/gotestsum
COPY --from=builder /build/mage /usr/local/bin/mage

RUN apk add --no-cache make

RUN command -v test2json
RUN command -v gotestsum
RUN command -v kubectl
RUN command -v make
RUN command -v mage
