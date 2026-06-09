# CLI: ci

## Purpose

Executes steps within a GitLab CI job environment. This command is used for GitLab Functions in "shim" mode, where the GitLab Runner executor type does not natively support functions. In shim mode, environment variables and job variables are not separated properly -- some job variables will end up accessible via `${{ env.VAR }}` instead of `${{ vars.VAR }}`.

## Behavior

1. **Step source**: Steps YAML is read from the `STEPS` environment variable at command construction time. This variable contains only the `run:` portion of a step definition (not a full Spec+Step document). The CI command wraps the content as the `run` field before parsing.
2. **Working directory**: Uses `CI_PROJECT_DIR` if set, otherwise falls back to the current working directory.
3. **Job variables**: All environment variables prefixed with `CI_`, `GITLAB_`, or `DOCKER_` are automatically collected as job variables.
4. **Parsing and execution**: The YAML is parsed, compiled, and executed following the same flow as `run`, but using an allowlist of safe OS variables for the environment (CI-prefixed variables are collected separately as job variables, not included in the OS environment layer).
5. **Result reporting**: If `--write-steps-results` is set, writes `step-results.json` in JSON format. Unlike `run`, the file path and format are not configurable.
6. **Exit**: Returns an error wrapping the step execution failure, if any.

## Interface

### Command signature

| Command | Usage | Positional args |
|---------|-------|----------------|
| `ci` | `step-runner ci` | None |

### Flags

| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--write-steps-results` | bool | `false` | Write step-results.json file (may contain secrets) |

### Environment variables

| Variable | Description |
|----------|-------------|
| `STEPS` | YAML string defining the steps to execute |
| `CI_PROJECT_DIR` | Working directory for step execution |
| `CI_*`, `GITLAB_*`, `DOCKER_*` | Automatically collected as job variables |

### Exit codes

A command error causes a non-zero exit code (1). No error causes exit code 0. Usage errors are silenced.

## Constraints

- **Requires the GitLab CI environment**: The `STEPS` environment variable must contain valid YAML. Without it, the command fails during YAML unmarshalling.
- **Result files may contain secrets**: The `--write-steps-results` flag is documented as potentially writing secrets. Users must handle the output file securely.

## Edge Cases

- **Empty `STEPS`**: YAML unmarshalling of an empty string produces a nil step list, which may cause downstream errors during compilation or execution.
- **Step result write failure**: An error writing the result report is printed to stdout but does not affect the command's exit code.

## Dependencies

- **ci-integration**: The `ci` command implements the GitLab CI execution path, reading steps from the `STEPS` variable and collecting CI environment variables as job variables.
- **inputs-outputs**: Inputs are passed to the step and optionally step results are written to disk.
- **environment-scoping**: The `ci` command includes CI-prefixed variables in the environment and layers job variables as the global environment.
