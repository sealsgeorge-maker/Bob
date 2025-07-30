# Kubernetes Executor Step PoC - Reproduction Guide

## Quick Setup
To reproduce this demo, clone with submodules:

```bash
git clone --recurse-submodules git@gitlab.com:gitlab-org/gitlab-runner.git
cd gitlab-runner
git checkout jburnett/kubernetes-executor-step  # or the appropriate branch
```

Or if already cloned:

```bash
git submodule init
git submodule update
```

## Submodule Details
- **step-runner**: `git@gitlab.com:gitlab-org/step-runner.git` (branch: `jburnett-grpc-steps`)
  - Commit: `b2ddb7cb84f67c958ea1cd953e810028c7057a0e`
  - Contains the gRPC step framework implementation

- **hello-kubernetes-executor-step**: `git@gitlab.com:josephburnett/hello-kubernetes-executor-step.git` (branch: `main`)
  - Commit: `30178d40e30157958d12c01d66825e7b2f908762`
  - Contains the Kubernetes executor plugin implementation

## Running the Demo
Once submodules are set up:

```bash
# Run the complete demonstration
./demo/demo-complete.nu

# Or run individual components
./demo/validate-components.nu
./demo/troubleshoot.nu
```

## Manual Submodule Setup (if needed)
If you need to set up submodules manually:

```bash
# Remove any existing resources
rm -rf resources/

# Add submodules with specific branches
git submodule add -b jburnett-grpc-steps git@gitlab.com:gitlab-org/step-runner.git resources/step-runner
git submodule add -b main git@gitlab.com:josephburnett/hello-kubernetes-executor-step.git resources/hello-kubernetes-executor-step

# Initialize and update
git submodule init
git submodule update
```

## Verification
After setup, verify the components are present:

```bash
ls -la resources/
ls -la resources/step-runner/
ls -la resources/hello-kubernetes-executor-step/
./demo/validate-components.nu
```

## Architecture Overview
This PoC demonstrates:
- **Decoupled Architecture**: GitLab Runner → step-runner → gRPC plugins
- **Plugin System**: Kubernetes executor as a standalone gRPC plugin
- **Standard Interface**: Common input/output contracts for all executors
- **Reproducible Demo**: Complete setup via git submodules
