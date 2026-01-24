# Container Structure Tests

This directory contains configuration files for testing GitLab Runner container images using [container-structure-test](https://github.com/GoogleContainerTools/container-structure-test).

## Purpose

These tests ensure that our container images contain the expected files, have correct permissions, and that basic commands work as expected. This helps prevent regressions like missing scripts or binaries.

## Test Files

- `runner.yaml` - Tests for GitLab Runner images (alpine, ubuntu, ubi-fips variants)
- `helper-linux.yaml` - Tests for GitLab Runner Helper Linux images  
- `helper-windows.yaml` - Tests for GitLab Runner Helper Windows images

## What We Test

### Runner Images
- GitLab Runner binary exists at `/usr/bin/gitlab-runner`
- Clear Docker cache script exists at `/usr/share/gitlab-runner/clear-docker-cache`
- Both files have correct permissions (executable, owned by root)
- Clear Docker cache script starts with correct shebang (`#!/usr/bin/env bash`)
- `gitlab-runner --version` command works
- `gitlab-runner --help` command works
- Clear Docker cache script help works

### Helper Images (Linux)
- GitLab Runner Helper binary exists at `/usr/bin/gitlab-runner-helper`
- Binary has correct permissions (executable, owned by root)
- Binary can be executed with --help argument (expected to exit with code 1)

### Helper Images (Windows)
- GitLab Runner Helper binary exists at `/Program Files/gitlab-runner-helper/gitlab-runner-helper.exe`
- Binary can be executed with --help argument (expected to exit with code 1)

## How It Works

The tests run automatically in CI via the `test container structure` job in `.gitlab/ci/build.gitlab-ci.yml`. The job:

1. Uses the official container-structure-test image (`gcr.io/gcp-runtimes/container-structure-test:latest`)
2. Tests all built image variants (runner + helper images including Windows variants)
3. Generates JUnit XML reports for GitLab UI integration
4. Stores test results as artifacts with JUnit XML reports (available for 7 days)
5. Fails the pipeline if any tests fail

## Running Locally

To run these tests locally:

```bash
# Install container-structure-test
curl -LO https://github.com/GoogleContainerTools/container-structure-test/releases/latest/download/container-structure-test-linux-amd64
chmod +x container-structure-test-linux-amd64
sudo mv container-structure-test-linux-amd64 /usr/local/bin/container-structure-test

# Build images first
make runner-images helper-images

# Run the tests
ci/test_container_structure
```

## Adding New Tests

To add new tests:

1. Edit the appropriate YAML file (`runner.yaml`, `helper-linux.yaml`, or `helper-windows.yaml`)
2. Follow the [container-structure-test documentation](https://github.com/GoogleContainerTools/container-structure-test#tests)
3. Test locally before committing

## Example Test Types

```yaml
# File existence
fileExistenceTests:
  - name: 'My file exists'
    path: '/path/to/file'
    shouldExist: true
    permissions: '-rwxr-xr-x'

# Command execution  
commandTests:
  - name: 'Command works'
    command: 'my-command'
    args: ['--version']
    expectedOutput: ['My App']
    exitCode: 0

# File content
fileContentTests:
  - name: 'File has expected content'
    path: '/path/to/file'
    expectedContents: ['#!/bin/bash']
```