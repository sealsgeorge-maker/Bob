#!/usr/bin/env bash

set -eux

IFS="$(printf '\n\t')"

cd "$(dirname "${BASH_SOURCE[0]}")/.."
pwd

go mod tidy -v

(
  cd v2
  go mod tidy -v
)
