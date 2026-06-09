#!/usr/bin/env bash

set -euo pipefail

MOCKERY_VERSION=${GL_ASDF_MOCKERY_VERSION:-latest}

go install "github.com/vektra/mockery/v3@${MOCKERY_VERSION}"

echo "Regenerating mock files"
find . -name "mocks_test.go" -type f -delete

(
  cd v2
  mockery
)

# shellcheck disable=SC2317,SC2329
mock_files_status() {
  local status=$?
  echo

  if [[ $status -eq 0 ]]; then
    echo "Mock files are up-to-date!"
    exit 0
  fi

  echo "Mock files are not up-to-date! Run ./scripts/check-mock-files.sh locally and commit the changes in mock files"

  exit "${status}"
}

trap mock_files_status EXIT

echo
echo "Checking differences in committed files"
# shellcheck disable=SC2046
git --no-pager diff \
  --compact-summary \
  --exit-code \
  -- \
  $(git ls-files | grep -e "mocks_") || exit 1
echo "OK"

echo
echo "Searching for files not tracked in Git"
git ls-files -o | grep -e "mocks_" && exit 1
echo "OK"

exit 0
