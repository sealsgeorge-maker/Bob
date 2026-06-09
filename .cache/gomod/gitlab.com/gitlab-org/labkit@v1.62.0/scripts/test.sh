#!/usr/bin/env bash

set -eux

IFS="$(printf '\n\t')"

cd "$(dirname "${BASH_SOURCE[0]}")/.."
pwd

test_args=()

if [ "${CI:-}" = "true" ]; then
  test_args+=(-race)
  test_args+=(-tags "${BUILD_TAGS:-}")
else
  test_args+=(-short)
fi

go test "${test_args[@]}" ./...

(
  cd v2
  go test "${test_args[@]}" ./...
)
