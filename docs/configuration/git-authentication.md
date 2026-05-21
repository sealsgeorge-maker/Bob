---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Git authentication in GitLab Runner
---


{{< details >}}

- Tier: Free, Premium, Ultimate
- Offering: GitLab.com, GitLab Self-Managed, GitLab Dedicated

{{< /details >}}

GitLab Runner uses the CI/CD job token (`CI_JOB_TOKEN`) to authenticate when cloning the repository and its submodules. By default, this token is embedded directly in Git URLs, but you can use the `FF_GIT_URLS_WITHOUT_TOKENS` feature flag to use a more secure credential helper approach.

## Authentication methods

GitLab Runner supports two authentication methods for Git operations:

### Default method (token in URL)

By default, GitLab Runner embeds the job token directly in Git URLs:

```plaintext
https://gitlab-ci-token:${CI_JOB_TOKEN}@gitlab.example.com/group/project.git
```

This method:

- Works out of the box without additional configuration
- May expose tokens in logs, Git configuration files, or error messages
- Is used when `FF_GIT_URLS_WITHOUT_TOKENS` is `false` (default)

### Secure method (credential helper)

When `FF_GIT_URLS_WITHOUT_TOKENS` is enabled, GitLab Runner:

- Removes tokens from URLs
- Creates a temporary credential helper configuration file (`cred-helper.conf`)
- Configures Git to use a credential helper that provides the token from the `CI_JOB_TOKEN` environment variable
- Applies this configuration to all Git operations including submodules

The credential helper automatically responds to Git authentication requests with:

- Username: `gitlab-ci-token`
- Password: Value from `${CI_JOB_TOKEN}` environment variable

This method:

- Prevents token exposure in logs and configuration files
- Requires Git 2.9 or later
- Is more secure for handling sensitive repositories

## Enabling secure Git authentication

To enable the secure authentication method, set the `FF_GIT_URLS_WITHOUT_TOKENS` feature flag. See [Feature flags documentation](feature-flags.md#enable-feature-flag-in-pipeline-configuration) for the different ways to enable feature flags in GitLab Runner.

## Git submodules authentication

Git submodules use the same authentication method as the main repository. When submodules are hosted on the same GitLab instance, they authenticate using the same job token.

For detailed information about Git submodules in CI/CD, see [Using Git submodules with GitLab CI/CD](https://docs.gitlab.com/ee/ci/git_submodules.html).

### How Git evaluates credential configurations

When Git needs credentials for a repository, it evaluates configurations in a specific order:

1. **Most specific URL match wins**: Git matches credentials from the most specific to least specific URL
   - `https://gitlab.com/group/project.git` (exact repository)
   - `https://gitlab.com/group/` (path prefix)
   - `https://gitlab.com` (domain)
   - `https://` (protocol only)

1. **Submodule traversal order**: When using `git submodule update --recursive`:
   - Submodules are processed **breadth-first** (all submodules at the current level before going deeper)
   - Within each level, submodules are processed in the order they appear in `.gitmodules`
   - Each submodule's authentication is resolved independently using the URL matching rules above

For more details on Git's credential system, see the [official Git documentation on credentials](https://git-scm.com/docs/gitcredentials) and [Git submodules](https://git-scm.com/book/en/v2/Git-Tools-Submodules).

### How GitLab Runner configures credentials

When `FF_GIT_URLS_WITHOUT_TOKENS` is enabled, GitLab Runner automatically creates a credential helper configuration file and includes it for all Git operations:

You can use the same approach in your jobs to add additional credential helpers:

```yaml
configure_additional_auth:
  variables:
    GIT_SUBMODULE_STRATEGY: none
    FF_GIT_URLS_WITHOUT_TOKENS: "true"

  before_script:
    # Create your own credential helper configuration
    - |
      cat > "${CI_PROJECT_DIR}/.git-credentials-helper" << EOF
      [credential "https://external-gitlab.com"]
          helper = !f() { if [ "\$1" = "get" ]; then echo "username=deploy-token"; echo "password=${EXTERNAL_TOKEN}"; fi }; f
      EOF

    # Include both GitLab Runner's config and your custom config
    - git -c include.path="${RUNNER_TEMP_PROJECT_DIR}/cred-helper.conf" -c include.path="${CI_PROJECT_DIR}/.git-credentials-helper" submodule update --init --recursive

  script:
    - echo "Submodules initialized with multiple credential configurations"
```

### Requirements for submodule access

For successful submodule cloning:

1. **The user who triggers the pipeline must have access to all submodules**
   - The job token inherits permissions from the user who triggered the pipeline
   - If the user lacks access to a private submodule, cloning will fail

1. **Submodules must be accessible via HTTPS**
   - When using relative URLs, they resolve relative to the main repository
   - SSH URLs can be converted to HTTPS using `GIT_SUBMODULE_FORCE_HTTPS`

## Important considerations

{{< alert type="warning" >}}
**Important**: When using `GIT_SUBMODULE_STRATEGY: normal` or `recursive`, GitLab Runner initializes submodules **before** the `before_script` runs. Therefore, configuring authentication in `before_script` is too late. You must handle submodules manually if the pipeline user doesn't have access to all submodules.
{{< /alert >}}

{{< alert type="note" >}}
**Note**: The examples below assume Git is available in your build image. If using a minimal image, you may need to install Git first:

```yaml
before_script:
  - apt-get update && apt-get install -y git  # For Debian/Ubuntu
  # or
  - apk add git  # For Alpine
```

{{< /alert >}}

## Example configurations

### Basic submodule setup (when user has access)

```yaml
# .gitlab-ci.yml
variables:
  GIT_SUBMODULE_STRATEGY: normal
  FF_GIT_URLS_WITHOUT_TOKENS: "true"

test:
  script:
    - echo "Submodules cloned securely"
```

**Note**: This only works if the user triggering the pipeline has access to all submodules. The `CI_JOB_TOKEN` inherits the permissions of the triggering user.

### Manual submodule handling

You must disable automatic submodule initialization and handle authentication manually in these cases:

1. **The pipeline triggering user doesn't have access to private submodules**
1. **Submodules require different authentication tokens** (e.g., different projects with different access tokens)
1. **Submodules are hosted on different GitLab instances or external repositories**
1. **You need to clone only specific submodules** (not all of them)
1. **Submodules use different authentication methods** (e.g., some use deploy tokens, others use project tokens)

**Benefits of manual handling:**

- Full control over when and how submodules are initialized
- Can configure different authentication for different submodules
- Works with the secure `FF_GIT_URLS_WITHOUT_TOKENS` approach
- Can selectively initialize only needed submodules

#### Single private submodule

**Using credential helpers (secure approach):**

```yaml
build_job:
  variables:
    # Disable automatic submodule initialization
    GIT_SUBMODULE_STRATEGY: none
    FF_GIT_URLS_WITHOUT_TOKENS: "true"

  before_script:
    # Configure credential helper for private submodule
    - |
      git config --global credential.https://gitlab.example.com/private-group/secured-repo.git.helper '!f() {
        if [ "$1" = "get" ]; then
          echo "username=project-token"
          echo "password=${PROJECT_ACCESS_TOKEN}"
        fi
      }; f'

    # Manually initialize and update submodules
    - git submodule sync --recursive
    - git submodule update --init --recursive

  script:
    - echo "Building with manually initialized submodules"
```

**Using URL rewriting (simpler approach):**

```yaml
build_job:
  variables:
    # Disable automatic submodule initialization
    GIT_SUBMODULE_STRATEGY: none

  before_script:
    # Configure Git to rewrite URLs with embedded credentials
    - git config --global url."https://project-token:${PROJECT_ACCESS_TOKEN}@gitlab.example.com/".insteadOf "https://gitlab.example.com/"

    # Manually initialize and update submodules
    - git submodule sync --recursive
    - git submodule update --init --recursive

  script:
    - echo "Building with manually initialized submodules"
```

#### Multiple private submodules with different credentials

**Using credential helpers (secure approach):**

```yaml
# .gitlab-ci.yml
variables:
  GIT_SUBMODULE_STRATEGY: none  # Disable automatic initialization
  FF_GIT_URLS_WITHOUT_TOKENS: "true"

before_script:
  # Configure credential helpers for different repositories
  - |
    # Private repository with [project access token](https://docs.gitlab.com/ee/user/project/settings/project_access_tokens.html)
    git config --global credential.https://gitlab.example.com/private-group/secured-repo.git.helper '!f() {
      if [ "$1" = "get" ]; then
        echo "username=project-token"
        echo "password=${PROJECT_ACCESS_TOKEN}"
      fi
    }; f'

    # Another repository with [deploy token](https://docs.gitlab.com/ee/user/project/deploy_tokens/)
    git config --global credential.https://gitlab.example.com/restricted-group/internal-tools.git.helper '!f() {
      if [ "$1" = "get" ]; then
        echo "username=deploy-token"
        echo "password=${DEPLOY_TOKEN}"
      fi
    }; f'

  # Manually initialize submodules after authentication is configured
  - git submodule sync --recursive
  - git submodule update --init --recursive

build:
  script:
    - echo "Building with multiple private submodules"
```

**Using URL rewriting (simpler approach):**

```yaml
# .gitlab-ci.yml
variables:
  GIT_SUBMODULE_STRATEGY: none  # Disable automatic initialization

before_script:
  # Configure URL rewriting for different repositories
  - git config --global url."https://project-token:${PROJECT_ACCESS_TOKEN}@gitlab.example.com/private-group/".insteadOf "https://gitlab.example.com/private-group/"
  - git config --global url."https://deploy-token:${DEPLOY_TOKEN}@gitlab.example.com/restricted-group/".insteadOf "https://gitlab.example.com/restricted-group/"

  # Manually initialize submodules after authentication is configured
  - git submodule sync --recursive
  - git submodule update --init --recursive

build:
  script:
    - echo "Building with multiple private submodules"
```

### SSH submodules with HTTPS main repository

When your main repository uses HTTPS but submodules use SSH URLs, authentication fails because the job token only works with HTTPS.

```yaml
# .gitlab-ci.yml
variables:
  GIT_SUBMODULE_STRATEGY: normal
  GIT_SUBMODULE_FORCE_HTTPS: "true"  # Force HTTPS for all submodules
  FF_GIT_URLS_WITHOUT_TOKENS: "true"  # Optional: enable secure authentication

test:
  script:
    - echo "Submodules with SSH URLs are automatically converted to HTTPS"
```

### Debugging submodule authentication

```yaml
debug_submodules:
  variables:
    GIT_SUBMODULE_STRATEGY: normal
    FF_GIT_URLS_WITHOUT_TOKENS: "true"
    # Enable Git debugging
    GIT_CURL_VERBOSE: "1"
    GIT_TRACE: "1"

  script:
    # Check submodule configuration
    - git submodule status
    # Verify authentication is working
    - git submodule update --init --recursive
```

## Shell executor considerations

When using the shell executor with `FF_GIT_URLS_WITHOUT_TOKENS` enabled, be aware that:

- The credential helper configuration file (`cred-helper.conf`) is created in a shared location
- Multiple concurrent jobs on the same runner may conflict when writing to this file
- This can cause authentication failures or jobs using incorrect credentials

**Recommended approach for shell executor**:

- Keep `FF_GIT_URLS_WITHOUT_TOKENS` disabled (default) to avoid conflicts
- Or ensure jobs are not running concurrently on the same shell runner

## Security considerations

1. **Token exposure**: Without `FF_GIT_URLS_WITHOUT_TOKENS`, tokens may appear in:
   - Git configuration files
   - Log files
   - Error messages
   - Process listings

1. **With `FF_GIT_URLS_WITHOUT_TOKENS` enabled**:
   - Tokens are kept in environment variables only
   - Credential helpers provide tokens on demand
   - Significantly reduces token exposure risk

1. **Permission inheritance**: Job tokens inherit permissions from the pipeline trigger user, which may have unintended access implications

1. **Token rotation**: Job tokens are rotated automatically unless `FF_DISABLE_AUTOMATIC_TOKEN_ROTATION` is set

## Troubleshooting

### Enable verbose logging

```yaml
variables:
  GIT_CURL_VERBOSE: "1"
  GIT_TRACE: "1"
```

### Verify token permissions

```yaml
verify_access:
  script:
    # Check if token can access the main repository
    - git ls-remote https://gitlab-ci-token:${CI_JOB_TOKEN}@gitlab.example.com/group/project.git

    # Check submodule access
    - git ls-remote https://gitlab-ci-token:${CI_JOB_TOKEN}@gitlab.example.com/group/submodule.git
```

### Common solutions

1. **For permission errors**: Ensure the pipeline trigger user has access to all repositories
1. **For HTTPS/SSH mismatches**: Use `GIT_SUBMODULE_FORCE_HTTPS=true`
1. **For token leakage concerns**: Enable `FF_GIT_URLS_WITHOUT_TOKENS=true`
1. **For cross-instance submodules**: Configure additional authentication in `before_script`

## Related topics

- [Feature flags](feature-flags.md)
- [GitLab CI/CD job token](https://docs.gitlab.com/ee/ci/jobs/ci_job_token.html)
- [Git submodules](https://docs.gitlab.com/ee/ci/git_submodules.html)
- [Pipeline security](https://docs.gitlab.com/ee/ci/pipelines/pipeline_security.html)
