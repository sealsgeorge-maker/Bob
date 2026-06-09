#!/usr/bin/env bash
set -euo pipefail

# Script to regenerate protobuf code for the config module

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
CONFIG_DIR="${REPO_ROOT}/v2/config"

# Check if buf is available
if ! command -v buf &>/dev/null; then
  echo "Error: buf is not installed or not in PATH"
  echo "Install with: mise install buf"
  exit 1
fi

echo "==> Generating config module proto (options.proto)"
cd "${CONFIG_DIR}"
buf generate

echo ""
echo "==> Tidying Go modules"
cd "${CONFIG_DIR}"
go mod tidy
