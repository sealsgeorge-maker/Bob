# CI Integration

## Purpose

CI integration is the bridge between a GitLab CI/CD job and Step Runner. The `ci` command reads step definitions from the `STEPS` environment variable, prepares job variables from the CI environment, constructs an execution context, and runs the steps locally without a gRPC server. In the gRPC path, the `Run` method on `StepRunnerService` performs an equivalent flow, receiving steps and job variables from a `RunRequest` instead of the environment.

## Behavior

### CI command flow

1. **Read STEPS**: The `ci` command reads the `STEPS` environment variable at startup. This variable contains a YAML document describing the steps to execute (the `run:` portion of a step definition).
2. **Parse YAML**: The YAML content is parsed into a step definition by wrapping it as the `run` field. The CI command parses only the `run` field, unlike the gRPC path which parses both a `spec` and step document with strict unknown-field rejection.
3. **Compile**: The parsed step is compiled into its protobuf representation.
4. **Determine work directory**: Uses `CI_PROJECT_DIR` if set, otherwise falls back to the current working directory.
5. **Collect job variables**: Scans all OS environment variables and collects those with prefixes `CI_`, `GITLAB_`, or `DOCKER_` into a job variables map.
6. **Build OS environment**: Creates an environment containing only an allowlist of safe OS variables (e.g., `PATH`, `LANG`, `SHELL`, `TERM`, `TMPDIR`, `TZ`, `USER`, proxy variables). All other OS variables are excluded. Additionally, any variable names listed in the `RUNNER_JOB_VAR_NAMES` env var are excluded from this layer.
7. **Build global environment**: Layers system-level variables (e.g., `CI_FUNCS_LOG_LEVEL`) on top of the OS environment.
8. **Construct global context**: Creates a global context with the work directory, job variables, global environment, and stdout/stderr.
9. **Parse and execute**: The step parser resolves the step tree, creates a `StepsContext`, and runs the steps.
10. **Optional result reporting**: If `--write-steps-results` is passed, writes a `step-results.json` file after execution. This file may contain secrets.

### gRPC service flow

The `StepRunnerService.Run` method performs a similar flow but receives its inputs from a `RunRequest` protobuf message:

1. Steps are passed as a string in `request.Steps` and parsed with strict unknown-field rejection.
2. Job variables come from `request.Job.Variables`, with file-type variables written to a temp directory and their paths substituted as the value.
3. The work directory comes from `request.WorkDir`, overridden by `request.Job.BuildDir` if present.
4. Run environment variables from `request.Env` are layered on top of global environment as an additional lexical scope.
5. Execution is asynchronous -- the step runs in the background and its status is tracked via the jobs map.

### Variable preparation (gRPC path)

Variable preparation processes job variables from the run request:

1. Each variable has a key, value, whether it is a file-type variable, and whether it is masked.
2. **File variables**: For file-type variables, the value returned is a file path (`<tmpPath>/<key>`) instead of the raw value. The actual value is written to that path with mode `0600`.
3. **Non-file variables**: The value is returned as-is.
4. The result is a job variables map used for expression interpolation and environment construction.

### Variable filtering from OS environment

The `RUNNER_JOB_VAR_NAMES` environment variable contains a gzip-compressed, base64-encoded, semicolon-separated list of variable names. These names identify CI job variables that were injected into the OS environment by GitLab Runner. Step Runner excludes these names from the OS environment layer so that job variables are only available through the explicit job variables channel, preventing duplication and ensuring correct scoping.

Decompression steps:
1. Base64-decode the value of `RUNNER_JOB_VAR_NAMES`.
2. Gzip-decompress the result.
3. Split by `;` to get individual variable names.
4. Exclude these names (and `RUNNER_JOB_VAR_NAMES` itself) when building the OS environment.

### OS environment allowlist (CI command)

When running via the `ci` command, `NewEnvironmentFromOSWithKnownVars` restricts the OS environment to exactly these variables:

`HTTPS_PROXY`, `HTTP_PROXY`, `LANG`, `LC_ALL`, `LC_CTYPE`, `LOGNAME`, `NO_PROXY`, `PATH`, `SHELL`, `TERM`, `TMPDIR`, `TZ`, `USER`, `all_proxy`, `http_proxy`, `https_proxy`, `no_proxy`

All other OS variables are dropped from the OS environment layer. The `RUNNER_JOB_VAR_NAMES` filtering is applied on top of this allowlist.

## Interface

### Environment variables consumed

| Variable | Description |
|---|---|
| `STEPS` | YAML content describing the steps to run. Read by the `ci` command at startup. |
| `CI_PROJECT_DIR` | Used as the work directory. Falls back to `$PWD` if unset. |
| `CI_*`, `GITLAB_*`, `DOCKER_*` | Collected as job variables by the `ci` command. |
| `RUNNER_JOB_VAR_NAMES` | Base64+gzip-encoded semicolon-separated list of job variable names to exclude from OS environment. |
| `CI_FUNCS_LOG_LEVEL` | Controls log verbosity. Accepted values: `info` (default), `debug`, `warn`, `error`. |

### CI command flags

| Flag | Default | Description |
|---|---|---|
| `--write-steps-results` | `false` | Write a `step-results.json` file after execution. Warning: this file may contain secrets. |

### gRPC interface

The `Run` RPC accepts a request containing:
- `Id` -- unique job identifier.
- `Steps` -- YAML string (Spec + Step documents).
- `WorkDir` -- base working directory.
- `Env` -- additional run-level environment variables.
- `Job` -- optional job message with `Variables`, `BuildDir`, and `Timeout`.

## Constraints

- The `ci` command is a temporary workaround. It exists because steps are not yet plumbed through GitLab Runner via gRPC. Once the Runner sends steps over the gRPC `Run` call (with an explicit `work_dir`), the `ci` command will be removed.
- The `ci` command requires a GitLab CI environment. Without `STEPS` set, execution fails immediately.
- Variable name filtering via `RUNNER_JOB_VAR_NAMES` requires the value to be valid base64-encoded gzip data. If decoding or decompression fails, the error propagates and startup fails.
- File-type variables are written with mode `0600` (owner read/write only).
- The `ci` command's job variable collection is prefix-based (`CI_`, `GITLAB_`, `DOCKER_`). Variables with other prefixes are not treated as job variables.
- In the gRPC path, YAML parsing uses strict unknown-field rejection. The `ci` command's YAML parsing does not apply this strictness (it parses only the `run` field).
- Log level must be one of `info`, `debug`, `warn`, `error`. Any other value causes a startup error.

## Edge Cases

- **Empty STEPS**: Unmarshalling an empty string produces a `Step` with a nil `Run` field. Behavior depends on how `Compile` and the step parser handle a nil run definition.
- **Malformed YAML in STEPS**: YAML parsing returns an error, which is wrapped with the original STEPS content in the error message for debugging.
- **Missing `RUNNER_JOB_VAR_NAMES`**: If the variable is unset or empty, no job variable names are filtered from the OS environment. This is the normal case for local development.
- **Compressed variable names with empty content**: If `RUNNER_JOB_VAR_NAMES` is set but decompresses to an empty string, no filtering occurs.
- **No `CI_PROJECT_DIR`**: The `ci` command falls back to the current working directory. If that also fails, the work directory is empty.
- **Duplicate job ID in gRPC**: If `Run` is called with an ID that already exists in the jobs map, it returns immediately with an empty `RunResponse` without re-executing.
- **Nil Job in gRPC request**: Variable preparation handles a nil job by returning an empty job variables map. The timeout defaults to 2 hours.
- **File variable key collisions with temp path**: File variables are written to `<tmpPath>/<key>`. If two variables share the same key, the last one written wins.

## Dependencies

- **grpc-api**: The `StepRunnerService.Run` method is the gRPC entry point for step execution.
- **environment-scoping**: The CI integration constructs the environment scope hierarchy (OS env, global env, run env) that steps execute within.
- **schema-validation**: Both paths use the schema package to parse and validate YAML step definitions.
- **job-lifecycle**: The gRPC path creates and manages `Job` instances that track execution state, logs, and cleanup.
- **expression-evaluation**: Job variables and environment values flow into the expression evaluation context for `${{ }}` interpolation.
