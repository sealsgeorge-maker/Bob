#!/usr/bin/env bash

set -eux
IFS="$(printf '\n\t')"

cd "$(dirname "${BASH_SOURCE[0]}")/.."
pwd

go build \
  -tags "${BUILD_TAGS:-}" \
  ./...

(
  cd v2
  go build -tags "${BUILD_TAGS:-}" ./...
)
