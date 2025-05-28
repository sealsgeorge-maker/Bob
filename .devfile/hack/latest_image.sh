#!/usr/bin/env bash

# Get the latest default devfile image.

set -euo pipefail

# Check if yq is installed
if ! command -v yq &> /dev/null; then
  echo "Error: yq is not installed. Please install yq to continue." >&2
  exit 1
fi

# URL of the default devfile
DEFAULT_DEVFILE_URL="https://gitlab.com/gitlab-org/gitlab/-/raw/master/ee/lib/remote_development/settings/default_devfile.yaml"

# Get the URL to the default devfile from the Dockerfile
URL=$(echo "$DEFAULT_DEVFILE_URL" | tr -d '# ' || echo "")

if [ -z "$URL" ]; then
  echo "Error: Could not find default devfile URL in Dockerfile" >&2
  exit 1
fi

# Check if authentication token is available
if [ -z "${GITLAB_TOKEN:-}" ]; then
  echo "Warning: GITLAB_TOKEN is not set. Trying without authentication." >&2
  # Fetch the default devfile content without authentication
  DEVFILE_CONTENT=$(curl -s "$URL" || echo "")
else
  # Fetch the default devfile content with authentication
  DEVFILE_CONTENT=$(curl -s -H "PRIVATE-TOKEN: ${GITLAB_TOKEN}" "$URL" || echo "")
fi

if [ -z "$DEVFILE_CONTENT" ]; then
  echo "Error: Failed to fetch content from $URL" >&2
  exit 1
fi

# Extract the image URL from the devfile content using yq
# This assumes the devfile is YAML and we're extracting the image field from components with the name 'development-environment'
IMAGE_NAME=$(echo "$DEVFILE_CONTENT" | yq -r '.components[] | select(.name == "development-environment") | .container.image' 2>/dev/null || echo "")

if [ -z "$IMAGE_NAME" ]; then
  echo "Error: Could not extract image name from devfile content" >&2
  echo "$DEVFILE_CONTENT" >&2
  exit 1
fi

# Remove quotes if present
IMAGE_NAME=$(echo "$IMAGE_NAME" | tr -d '"')

# Output only the image name to stdout for piping to other scripts
echo "$IMAGE_NAME"

