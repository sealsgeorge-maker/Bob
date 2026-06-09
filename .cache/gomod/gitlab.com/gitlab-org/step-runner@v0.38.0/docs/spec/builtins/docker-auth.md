# Docker Auth

## Purpose

The `docker/auth` builtin configures Docker registry authentication so that subsequent steps can fetch or push GitLab
functions from authenticated OCI registries. It produces a Docker config and exports it as `DOCKER_AUTH_CONFIG`, which
the step runner uses when resolving OCI function references. It supports three mutually exclusive authentication
methods: username/password credentials, credential helpers, and credential stores.

## Behavior

1. **Parse inputs**: The step reads `registry`, `username`, `password`, `helper_name`, `store_name`, and `config_file`
   from the step context. All inputs default to empty strings. The `password` input is sensitive and must not be logged
   or exposed in outputs.
2. **Validate auth method**: Exactly one authentication method must be specified. The three methods are determined by
   which inputs are non-empty:
   - **Username auth**: `username` is set.
   - **Credential helper**: `helper_name` is set.
   - **Credential store**: `store_name` is set. If none are set, the step fails. If more than one is set, the step
   fails.
3. **Load existing config**: If `config_file` is set and points to an existing file, its contents are loaded as the base
   Docker config. New entries are merged into the existing config, preserving any previously configured registries. If
   `config_file` is empty or the file does not exist, an empty config is used as the base.
4. **Apply auth method**:
   - **Username auth**: Requires `registry`. Encodes `username:password` as base64 and adds an entry to the `auths` map
   keyed by `registry`.
   - **Credential helper**: Requires `registry`. Adds an entry to the `credHelpers` map keyed by `registry` with the
   helper name as the value.
   - **Credential store**: Sets the top-level `credsStore` field to the store name. No `registry` is required.
5. **Write outputs**: The resulting Docker config is written as the `auth` output (a struct). The config is also
   exported as the `DOCKER_AUTH_CONFIG` variable (a JSON string), making it available to subsequent sibling steps via
   `${{ export.DOCKER_AUTH_CONFIG }}`.

## Interface

### YAML syntax

```yaml
run:
  # Username/password authentication
  - name: docker_login
    func: builtin://docker/auth
    inputs:
      registry: registry.example.com
      username: ${{ env.DOCKER_USER }}
      password: ${{ env.DOCKER_PASS }}

  # Credential helper (e.g. ECR)
  - name: ecr_login
    func: builtin://docker/auth
    inputs:
      registry: 123456.dkr.ecr.us-east-1.amazonaws.com
      helper_name: ecr-login

  # Credential store
  - name: keychain_login
    func: builtin://docker/auth
    inputs:
      store_name: osxkeychain

  # Merge with existing config
  - name: additional_login
    func: builtin://docker/auth
    inputs:
      registry: ghcr.io
      username: ${{ env.GH_USER }}
      password: ${{ env.GH_TOKEN }}
      config_file: /path/to/existing/config.json
```

### Inputs

| Name | Type | Required | Default | Sensitive | Description |
|------|------|----------|---------|-----------|-------------|
| `registry` | string | conditional | `""` | no | Registry hostname. Required for username auth and credential helper methods. |
| `username` | string | conditional | `""` | no | Registry username. Triggers username auth method when non-empty. |
| `password` | string | no | `""` | yes | Registry password. Used with username auth. |
| `helper_name` | string | conditional | `""` | no | Credential helper name (e.g. `ecr-login`). Triggers credential helper method when non-empty. |
| `store_name` | string | conditional | `""` | no | Credential store name (e.g. `osxkeychain`). Triggers credential store method when non-empty. |
| `config_file` | string | no | `""` | no | Path to an existing Docker config to merge into. |

### Outputs

| Name | Type | Description |
|------|------|-------------|
| `auth` | struct | Docker config structure containing `auths`, `credHelpers`, and `credsStore` fields as applicable. |

### Exports

| Name | Type | Description |
|------|------|-------------|
| `DOCKER_AUTH_CONFIG` | string | The Docker config serialized as a JSON string. The step runner uses this variable to authenticate to OCI registries when fetching GitLab functions in subsequent steps. |

## Constraints

- Exactly one authentication method must be specified. Setting none or more than one is an error.
- Username auth and credential helper both require `registry` to be non-empty.
- Credential store does not require `registry`.
- The `password` input is marked sensitive and must not appear in logs or diagnostic output.

## Edge Cases

- **Empty password with username**: Username auth proceeds with an empty password. The base64-encoded auth entry
  contains `username:` with no password portion.
- **Config file does not exist**: If `config_file` is set but the file does not exist, the step proceeds with an empty
  base config rather than failing.
- **Config file merge preserves existing entries**: When merging, existing registry entries in the base config are
  preserved alongside the new entry. If the same registry key already exists, the new entry overwrites it.

## Dependencies

- **builtin-functions**: The `docker/auth` step is registered as a builtin function and follows the builtin function
  lifecycle (registration, lookup, execution, panic recovery).
- **inputs-outputs**: Inputs are parsed from the step context with defaults applied from the spec. The output is written
  to the output file as newline-delimited JSON.
