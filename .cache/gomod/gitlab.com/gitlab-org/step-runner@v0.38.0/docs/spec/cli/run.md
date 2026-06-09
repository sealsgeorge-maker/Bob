# CLI: run

## Purpose

Executes a step locally in the current process, primarily for development and testing.

## Behavior

1. **Step resolution**: The step to execute is determined from, in priority order:
   - `--text-proto-step-file`: reads a file containing a text-format protobuf `Definition` and uses it directly.
   - Positional argument: interpreted as a function reference. If the value starts with `func:` it is used verbatim; otherwise it is wrapped as `func: <value>`.
   - `--git-url`: constructs a git-based function reference from `--git-url`, `--git-rev`, and `--git-dir`.
   - `--oci-registry`: constructs an OCI-based function reference from `--oci-registry`, `--oci-repository`, `--oci-tag`, `--oci-dir`, and `--oci-filename`.
   - If none of the above are provided, the command returns an error: `no step specified`.
2. **YAML construction**: For non-protobuf inputs, the command builds a YAML steps array containing a single step entry with the resolved function reference, plus any `--inputs` and `--env` values.
3. **Parsing and compilation**: The YAML is parsed into a step definition, compiled to a protobuf definition, and wrapped in a function descriptor.
4. **Initialization**: Dependencies are initialized (step parser, resource resolvers, etc.).
5. **Environment**: The OS environment is loaded, excluding variables prefixed with `CI_`, `GITLAB_`, `FF_`, or `DOCKER_ENV_`. Job variables from `--job` are layered on top as the global environment.
6. **Execution**: The parsed step is run synchronously. The working directory is the current directory.
7. **Result reporting**: If `--write-steps-results` is set or `--step-results-file` is provided, the step result is written to the specified file (or default) in the format given by `--step-results-format` (defaults to `json`, also supports `prototext`). Reporting errors are printed to stdout but do not cause a non-zero exit.
8. **Exit**: The command returns the error from step execution, if any.

## Interface

### Command signature

| Command | Usage | Positional args |
|---------|-------|----------------|
| `run` | `step-runner run [step-reference]` | Optional function reference |

### Flags

| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--oci-registry` | string | `""` | OCI registry host and optional port |
| `--oci-repository` | string | `""` | OCI repository name |
| `--oci-tag` | string | `""` | OCI tag |
| `--oci-dir` | string | `""` | Directory within OCI artifact |
| `--oci-filename` | string | `""` | Filename of function YAML in OCI artifact |
| `--git-url` | string | `""` | Git URL of function |
| `--git-rev` | string | `""` | Git revision |
| `--git-dir` | string | `""` | Directory within git repository |
| `--inputs` | key=value map | `{}` | Input values for the step |
| `--env` | key=value map | `{}` | Environment variables for the step |
| `--job` | key=value map | `{}` | Job variables for the step |
| `--text-proto-step-file` | string | `""` | File containing a text protobuf step definition |
| `--write-steps-results` | bool | `false` | Write step results file (may contain secrets) |
| `--step-results-file` | string | `""` | Path to write step results |
| `--step-results-format` | string | `json` | Output format: `json` or `prototext` |

### Exit codes

A command error causes a non-zero exit code (1). No error causes exit code 0. Usage errors are silenced.

## Constraints

- **`run` requires at least one step source**: Either a positional argument, `--text-proto-step-file`, `--git-url`, or `--oci-registry` must be provided.
- **Result files may contain secrets**: The `--write-steps-results` flag is documented as potentially writing secrets. Users must handle the output file securely.

## Edge Cases

- **Missing step**: If no positional argument and no `--git-url`, `--oci-registry`, or `--text-proto-step-file` flag is provided, the command returns `no step specified`.
- **Step result write failure**: An error writing the result report is printed to stdout but does not affect the command's exit code.

## Dependencies

- **resource-resolution**: The `run` command resolves function references from git, OCI, and local sources through the DI container's step parser.
- **inputs-outputs**: Inputs are passed to the step and optionally step results are written to disk.
- **environment-scoping**: The `run` command excludes CI-prefixed variables from the OS environment and layers job variables as the global environment.
