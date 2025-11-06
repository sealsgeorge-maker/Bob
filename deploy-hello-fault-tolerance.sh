#!/bin/bash
set -e

# Script to build and deploy GitLab Runner images for hello-fault-tolerance testing
# This builds the runner and helper images locally and pushes them to the
# hello-fault-tolerance project's container registry.

echo "=== Building and Deploying GitLab Runner Images ==="
echo ""

# Configuration
REGISTRY="registry.gitlab.com/josephburnett/hello-fault-tolerance"
RUNNER_IMAGE="${REGISTRY}/runner:dev"
HELPER_IMAGE="${REGISTRY}/helper:dev"

# Step 1: Build binaries and images for amd64 (GKE cluster architecture)
echo "Step 1/4: Building runner binary for amd64..."
echo "Note: Building for amd64 (GKE) even though you're on $(uname -m)"
echo ""
make out/binaries/gitlab-runner-linux-amd64

echo ""
echo "Step 2/4: Building helper binary for amd64..."
make out/binaries/gitlab-runner-helper/gitlab-runner-helper.linux-amd64

echo ""
echo "Step 3/4: Building Docker images..."
echo "This may take 5-10 minutes..."
echo ""
LOCAL_ARCH=amd64 make runner-and-helper-local-image

if [ $? -ne 0 ]; then
    echo "❌ Build failed"
    exit 1
fi

echo ""
echo "✓ Build complete"
echo ""

# Step 4: Tag images
echo "Step 4/6: Tagging images for deployment..."
docker tag gitlab-runner:local "${RUNNER_IMAGE}"
docker tag gitlab-runner-helper:local "${HELPER_IMAGE}"
echo "✓ Images tagged:"
echo "  - ${RUNNER_IMAGE}"
echo "  - ${HELPER_IMAGE}"
echo ""

# Step 5: Push images
echo "Step 5/6: Pushing images to registry..."
echo "Note: Make sure you're logged in to GitLab registry:"
echo "  docker login registry.gitlab.com"
echo ""

docker push "${RUNNER_IMAGE}"
if [ $? -ne 0 ]; then
    echo "❌ Failed to push runner image"
    echo "Make sure you're logged in: docker login registry.gitlab.com"
    exit 1
fi

docker push "${HELPER_IMAGE}"
if [ $? -ne 0 ]; then
    echo "❌ Failed to push helper image"
    exit 1
fi

echo ""
echo "✓ Push complete"
echo ""
echo "=== Deployment Complete ==="
echo ""
echo "Images deployed:"
echo "  Runner:  ${RUNNER_IMAGE}"
echo "  Helper:  ${HELPER_IMAGE}"
echo ""
echo "Next steps:"
echo "  1. Go to hello-fault-tolerance project"
echo "  2. Push to trigger pipeline, or run local test:"
echo "     cd ~/projects/hello-fault-tolerance"
echo "     git push  # triggers CI pipeline"
echo "     # OR"
echo "     ./scripts/local.sh setup  # for local testing"
echo ""
