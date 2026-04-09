#!/usr/bin/env bash

set -eux

IFS="$(printf '\n\t')"

cd "$(dirname "${BASH_SOURCE[0]}")/.."
pwd

golangci-lint run --new-from-rev HEAD --fix

(
  cd v2
  golangci-lint run --new-from-rev HEAD --fix
)
