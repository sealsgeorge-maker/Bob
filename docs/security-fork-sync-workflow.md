# Security Fork Sync Workflow

This document provides comprehensive guidance for maintaining synchronization between the GitLab Runner canonical repository (`gitlab-org/gitlab-runner`) and its security fork (`gitlab-org/security/gitlab-runner`).

## Overview

The security fork is used for developing and releasing security fixes before they are publicly disclosed. To maintain security, certain specialties must remain in the security fork and cannot be moved to the canonical repository.

## Background

As of the security fork resync around 2025-09-18 (commit [71e6f3a7](https://gitlab.com/gitlab-org/security/gitlab-runner/-/commit/71e6f3a76c248ed0eb0a2e44311bd80ed8f4d300)), most security specialties have been moved to the canonical repository through [MR !5906](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5906). However, some configurations must remain security-specific.

## Remaining Security Fork Specialties

The following configurations **cannot** be moved to canonical and must be manually applied after each security fork resync:

### 1. Hosted Runners Bridge Configuration

**Files affected:**
- `.gitlab/ci/hosted-runners-bridge.gitlab-ci.yml`
- `magefiles/hosted_runners.go`
- `magefiles/hosted_runners/bridge.go`
- `magefiles/hosted_runners/bridge_test.go`

**Key differences:**
- Uses `HOSTED_RUNNERS_BRIDGE_TOKEN` environment variable specific to security infrastructure
- Contains manual trigger rules for security releases:
  ```yaml
  - if: !reference [.if-security-runner-default-branch, if]
    changes: !reference [.code-backstage-patterns]
    when: manual
  ```

**Why it cannot be moved:** This configuration contains infrastructure-specific tokens and workflows that are unique to the security fork's environment.

### 2. Environment Variables

**Security-specific variables:**
- `HOSTED_RUNNERS_BRIDGE_TOKEN` - Used for hosted runners bridge communication
- `CI_REGISTRY_USER_CANONICAL` - Registry authentication for security releases
- `CI_REGISTRY_PASSWORD_CANONICAL` - Registry authentication for security releases

## Security Fork Resync Procedure

### Step 1: Automated Sync

1. Perform the standard Git merge/rebase from `canonical/main` to `security/main`
2. Most configurations will be automatically synchronized due to previous work in [MR !5906](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5906)

### Step 2: Manual Specialty Application

After the automated sync, manually verify and apply the following:

#### Hosted Runners Bridge Configuration

1. **Verify `.gitlab/ci/hosted-runners-bridge.gitlab-ci.yml` exists and contains:**
   ```yaml
   .hosted-runners-bridge:
     stage: postrelease
     extends:
       - .kubernetes runner
     variables:
       GITLAB_TOKEN: $HOSTED_RUNNERS_BRIDGE_TOKEN
     script:
       - mage hostedRunners:bridge
   ```

2. **Check manual trigger rules for security releases:**
   ```yaml
   hosted runners bridge bleeding edge:
     extends:
       - .hosted-runners-bridge
     rules:
       # ... other rules ...
       - if: !reference [.if-security-runner-default-branch, if]
         changes: !reference [.code-backstage-patterns]
         when: manual
   
   hosted runners bridge stable:
     extends:
       - .hosted-runners-bridge
     rules:
       # ... other rules ...
       - if: !reference [.if-security-runner-release-ref, if]
         changes: !reference [.code-backstage-patterns]
         when: manual
   ```

3. **Verify magefiles are present:**
   - `magefiles/hosted_runners.go`
   - `magefiles/hosted_runners/bridge.go`
   - `magefiles/hosted_runners/bridge_test.go`

#### Environment Variables

1. **Verify security-specific environment variables are configured in GitLab CI/CD settings:**
   - `HOSTED_RUNNERS_BRIDGE_TOKEN`
   - `CI_REGISTRY_USER_CANONICAL`
   - `CI_REGISTRY_PASSWORD_CANONICAL`

### Step 3: Validation

1. **Test pipeline execution:**
   - Create a test branch in the security fork
   - Verify that hosted runners bridge jobs are present and configured correctly
   - Check that security-specific rules are working (jobs should be manual for security releases)

2. **Verify Docker registry authentication:**
   - Ensure that the `overwrite_security_docker_variables` function in `.gitlab/ci/release.gitlab-ci.yml` is working correctly
   - Test that security releases can authenticate to the canonical registry

3. **Check Security Release MR template:**
   - Verify `.gitlab/merge_request_templates/Security Release.md` is present and up-to-date
   - Ensure AppSec workflow integration is intact

## Troubleshooting

### Common Issues

#### 1. Hosted Runners Bridge Jobs Missing

**Symptoms:** Hosted runners bridge jobs don't appear in pipelines

**Solution:**
1. Check that `.gitlab/ci/hosted-runners-bridge.gitlab-ci.yml` is included in `.gitlab-ci.yml`
2. Verify the file contains the correct job definitions
3. Ensure `HOSTED_RUNNERS_BRIDGE_TOKEN` is set in CI/CD variables

#### 2. Docker Registry Authentication Failures

**Symptoms:** Security releases fail to push to canonical registry

**Solution:**
1. Verify `CI_REGISTRY_USER_CANONICAL` and `CI_REGISTRY_PASSWORD_CANONICAL` are set
2. Check that `overwrite_security_docker_variables` function is present in release configuration
3. Ensure the function is called in the appropriate jobs

#### 3. Security-Specific Rules Not Working

**Symptoms:** Jobs that should be manual are running automatically, or vice versa

**Solution:**
1. Check that `.gitlab/ci/_rules.gitlab-ci.yml` contains all security-specific rule definitions
2. Verify that jobs are using the correct rule references
3. Test rule evaluation with different branch/tag patterns

### Validation Commands

```bash
# Check if hosted runners bridge configuration is present
grep -r "hosted-runners-bridge" .gitlab/ci/

# Verify security-specific rules exist
grep -r "if-security-" .gitlab/ci/_rules.gitlab-ci.yml

# Check for security release template
ls -la .gitlab/merge_request_templates/Security\ Release.md

# Verify magefiles are present
ls -la magefiles/hosted_runners*
```

## Related Resources

- **Original security specialties commit:** [71e6f3a7](https://gitlab.com/gitlab-org/security/gitlab-runner/-/commit/71e6f3a76c248ed0eb0a2e44311bd80ed8f4d300)
- **Canonical alignment MR:** [!5906](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5906)
- **Follow-up fix MR:** [!5914](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5914)
- **Documentation MR:** [!5916](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5916)
- **Related issue:** [#39058](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/39058)

## Handbook Reference

For additional context, see the [GitLab Runner handbook section on working with security forks](https://handbook.gitlab.com/handbook/engineering/devops/ops/verify/runner/#working-with-security-forks).

## Maintenance Notes

- This workflow should be reviewed and updated whenever significant changes are made to the CI/CD pipeline structure
- New security-specific configurations should be documented here immediately
- Consider automating validation steps where possible to reduce manual effort
- Regular testing of the security fork sync process is recommended to catch issues early