# Changelog

See [Releases](https://gitlab.com/gitlab-org/step-runner/-/releases) for when changes are released.

## v0.38.0

- Fix Job log timestamper splitting section markers at carriage returns, which stranded the trailing erase-line escape onto a separate log entry. See !524.

## v0.37.0

- Add timestamping and secret masking to the Job log pipeline. See !507.

## v0.36.0

- Add timeout error kind to StatusError. See !505.

## v0.35.0

- Bump Go version to 1.26.1. See !500.
- Implement function cancellation and graceful termination. See !495.
- **Breaking:** `moa` ordering operators (`<`, `<=`, `>`, `>=`) now return an error when
  operands are of different kinds or are not orderable; only `bool`, `number`, `string`, and `array` (compared elementwise)
  are orderable. See !502
- **Breaking:** the \\a (BEL) and \\v (vertical tab) escape sequences are no longer recognised in `moa` double-quoted strings;
  expressions that relied on them will now treat the backslash literally. See !502

## v0.34.0

- Add structured error reporting to job status via `StatusError` with `ErrorKind` enum, enabling clients to distinguish infrastructure failures from step failures without parsing error strings. See !469.

## v0.33.0

- Fix cloning steps when branch ref contains a forward slash. See !481.
- Catch panics in step function execution and return them as errors. See !438.
- Add Duo review rule to ensure MRs contain changelog entries. See !448.
- Recover panics in gRPC handlers and return `codes.Internal` to the caller instead of crashing the server goroutine. See !457.
- Implement Graceful Process Termination for Exec Function. See !463.
- Properly handle really long lines from subprocess output. See !471.
- Isolate builtin functions from step results by introducing a `BuiltinContext` interface. Builtins now receive only pre-expanded inputs, environment, and file paths instead of the full `StepsContext`. See !475.
- Add `docker/auth` builtin function for configuring Docker registry authentication. See !484.

## v0.32.0

- Allow the `proxy` command to accept a socket directory argument, matching `serve`. See !422.

## v0.31.0

- Removed `CI_STEPS_DEBUG: true`, use `CI_FUNCS_LOG_LEVEL: debug` instead. See !376.
- Add `function/oci/build` as the canonical name for the OCI build builtin, with `step/oci/build` still supported. See !410.
- Add `function/oci/publish` as the canonical name for the OCI promote builtin, with `step/oci/promote` still supported. See !410.

## v0.30.0

- Use fresh credentials when fetching Functions from git. See !378.
- Don't serve stale content when the Function cannot be fetched from git. See !378.

## v0.29.0

- Extract archive and temp directory names to constants. See !373.
- Correctly handle missing job timeout on client side. See !337.
- Log `Running step...` as a notice. See !372.

## v0.28.0

- OCI Functions can be fetched with the latest tag. See !371.
- Fix bug where the environment was incorrectly configured. See !361.
- Enforce job timeout on server side. See !368.

## v0.27.0

- Add debug logging when fetching a function. See !364.
- Rename `CI_STEPS_LOG_LEVEL` to `CI_FUNCS_LOG_LEVEL`. See !364.
- Filter job variables from the environment. See !365.
- Change user-visible references to step with function. See !366

## v0.26.0

- Remove `github.com/distribution/distribution/v3` dependencies from the step-runner go.mod. See !356.

## v0.25.0

- Remove builtin `step/oci/fetch` and make it internal to the step-runner. See !354.
- Add OCI short reference parsing. See !355.

## v0.24.0

- Job variables can be found using `${{ vars.VAR_NAME }}` instead of `${{ job.VAR_NAME }}`. See !345.
- Fix issue where functions cannot be fetched locally using an expression. See !350.
- The function directory can be found using `${{ func_dir }}` instead of `${{ step_dir }}`. See !346.
- Produce and sign a step-runner binaries checksum file. See !348.

## v0.23.0

- Expressions are evaluated using a new expression language, [Moa](https://gitlab.com/gitlab-org/moa). See !337.
- Remove warning about the legacy image. See !338.
- Reference Functions using `func:`, referencing `step:` as a fallback. See !340.
- Functions expect `func.yml`, and load `step.yml` as a fallback. See !339.
- Link to step-runner binaries in the release notes. See !344.

## v0.22.0

- Address some CVE issues. See !330.
- Improve error messages when expressions fail to parse or evaluate. See !333 and !334.

## v0.21.0

- Expose OCI fetch step as a function step. See !322.
- Remove unused code. See !324.
- Stop building step-runner images. See !325.
- Bump to latest moa revision. See !327.

## v0.20.0

- Migrate `pkg/api/expression` to using moa. This is a breaking change in the Go API. See !298

## v0.19.0

- Fix Windows Git repository path processing. See !317.
- Refactor logging in OCI fetch step. See !321

## v0.18.0

- Add Windows compatibility: step-runner now works on Windows with automatic path conversion for step executables. See !309.
- Script steps intentionally not supported on Windows (returns clear error message). See !309.
- Prevent API client from hanging when server is unreachable. See !302
- Remove/disable OCI steps module. See !313
- Expose OCI build step as a function step. See !314
- Fix logging for OCI build step. See !316

## v0.17.0

- Fix issue where promoting a step image fails to promote major and major.minor tags. See !292.
- Support steps as a function. See !301.
- Convert the script step from a dist step to a function step. See !303.

## v0.16.0

- Building a step image tars the image so it can be exported as a job artifact. See !275.
- Promote step image step takes `image_file` as a step input. See !276.
- Rename promote step image input from `to_image` to `to_repository`. See !276.
- Build step image exports a dotenv `build.env` file containing the built step image archive. See !276.
- Build step image outputs `archive.name` and `archive.size`. See !276.
- Expose API for expanding expressions that use job inputs. See !277.
- Promote step pushes an image extracted from the `from_image` tar archive. See !280.
- Build step requires `version` input instead of `image`. See !280.
- Fetch step caches steps OCI images. See !282.
- Build step requires `version` input instead of `image`. See !280.
- Rename promote step image input `image_file` to `archive`. See !287.
- Fix panic caused when step executes a file that does not exist. See !286.
- Fix stability of environment variables that contain mutations. See !286.

## v0.15.0

- Add `version` flag to step-runner binary. See !265.
- The promote step image step accepts `to_image` input instead of `to_registry`, and `to_repository`. See !271.
- File executable permissions are retained when building and fetching a step image. See !267.

## v0.14.0

- The build OCI image step allows paths to be specified relative to the `CI_PROJECT_DIR`. See !255.
- Authenticate when fetching from an OCI registry using the `DOCKER_AUTH_CONFIG` environment
    variable. See !256.
- Build darwin step-runner images. See !259.
- Expressions in struct keys are evaluated as strings. See !258.
- The build step image step accepts `image` input instead of `registry`, `repository` and `tag`. See !260.
- Rename build step output `ref` to `image`. See !260.
- Build step requires semantic version. See !262.
- Remove `to-version` input from promote step. See !264.

## v0.13.0

- Scripts can export variables to `${{ export_file }}`. See !253.

## v0.12.0

- Windows binaries now properly include `.exe` file extension for consistency.
- All platform binaries are now available for download as release assets directly attached to releases.
- Simplified binary upload process by using GitLab API directly instead of `glab` CLI tool, making it consistent with other steps like `create_gitlab_release`.
- Enhanced release notes now list available binary platforms (Windows, Linux, macOS, FreeBSD).

## v0.11.0

- Rename `oci/publish` to `step/oci/build` and remove the requirement for tag to comply with
  Semantic Versioning. See !227.
- Authenticate when pushing to an OCI registry using the `DOCKER_AUTH_CONFIG` environment
  variable. See !220.
- Upgrade Go to use version `1.24`. See !235.
- Promote built steps image using `step/oci/promote`. See !241.
- Rename `oci/fetch` to `step/oci/fetch`. See !240

## v0.10.0

- Expressions can be used when loading steps from file. See !219.

## v0.9.0

- Fix error preventing `oci/publish` pushing images to `registry.gitlab.com`. See !213.
- Print warning when using the legacy version of Steps. See !214.
- Steps can be loaded from the file system using an absolute path. See !215.
- Steps can be loaded using an expression. See !215.
- Fetching steps from an OCI registry uses a step to fetch. See !216.
- Remove `Dir` from the proto `SpecDefinition` as it is a runtime property. See !212.

## v0.8.0

- The `oci/publish` step produces outputs for `registry`, `repository`,
  `tag`, `ref`, and `digest`. See !197.
- Update MAJOR and MAJOR.MINOR tags when publishing an image. See !198.
- Downgrade minimum compatible Go version to 1.23.6. See !203.
- Steps distributed with step-runner are fetched using the `dist://` prefix instead of `builtin://`. See !201.
- Publishing steps as an OCI image publishes the `latest` tag if publishing
  latest version. See !205.
- The server command accepts a unix socket path on which to listen. See !206

## v0.7.0

- Inline script step to reduce external network calls. See !186.
- Upgrade Go to use version `1.24`. See !193.
- Support publishing steps using an OCI image. See !179, !180, !183, !184, !185, !189, and !192.
- Fix issue where nil environment caused a panic. See !195.

## v0.6.0

- Support steps built-in to the step-runner. See !180.
- Change OCI fetching syntax to use registry, repository and tag
  instead of url and version. See !181.
- Environment variable `CI_STEPS_LOG_LEVEL` is available to all running
  steps. See !189.
- OCI images can be fetched using a digest as the tag. See !192.

## v0.5.0

- Upgrade Go to use version `1.23`. See !176.
- Steps can be loaded from OCI images. See !178.

## v0.4.0

- The `bootstrap` command is idempotent. See !170.
- Script falls back to use `sh` when `bash` is not available. See [script!2](https://gitlab.com/components/script/-/merge_requests/2).
- Bootstrap command does not print version info. See !173.

## v0.3.0

- Accept dir and file after /-/. See !169.

### Breaking Changes:

- Steps must be in the `steps` folder in the repository unless the
  expanded step syntax is used. See !gitlab/177038 for documentation
  update.

## v0.2.1

- Initial working dir CI_PROJECT_DIR in CI. See !165.
- Ignore NoErrAlreadyUpToDate error when cloning a steps repo. See !166.

## v0.2.0

- Make the initial Run API call wait for the connection to be ready. See !161+.
- Log name of executing step. See !158+.

### Breaking Changes:

- **export_file format is the same as the output_file**. Key/values must be
  written in the form `name=JSON value`. See !157+.
- **output file format** (and export_file format) changed to be JSON on each line.
  Each line of JSON must have non-null `name` and `value` keys. See !159+.
- **Use `run:` instead of `steps:` to run a sequence of steps**. This is consistent with what is used
  when defining steps for a job in the `.gitlab-ci.yml` file. See !145+.

## v0.1.0

- Version the Step Runner

## v0.0.0

### Breaking Changes:

- **Input and output types must be declared in the spec**. Variables no longer
  default to `string`.

## v0.0.0

### Breaking Changes:

- **Output type `raw_string` removed**. Output variables can no longer
  be of type `raw_string`. Recommend changing the output type to `string` and
  surrounding the value in quotes when writing to the output file.

- **Default Output type changed to string**. Due to the `raw_string` type being
  removed.

## v0.0.0

### Breaking Changes:

- **Names must be alphanumeric**. All input and environment variable
  names must be alphanumeric. Specifically they must match the regular
  expression `^[a-zA-Z_][a-zA-Z0-9_]*$`. This makes expression easier
  to parse. This limitation was intended to be in place since Jan 4,
  2024
  (https://gitlab.com/gitlab-org/step-runner/-/commit/5a964c4ab52b71fc87a5e63e528d7024fc6043c7).
  However it mistakenly wasn't applied to the `ci` command.

## v0.0.0

### Added:

- **CHANGELOG**. Step Runner is currently in a pre-release state
  where all changes to the `main` branch are published under the
  `gitlab.com/gitlab-org/step-runner:v0` image tag. This makes changes
  immediately available in production. In order to communicate
  breaking changes clearly, we are establishing a CHANGELOG indexed by
  date. Currently **only** breaking changes will be included in the
  CHANGELOG. For a complete list of changes view the Git history or
  Merge Requests. Step Runner will print the commit at which it was
  built to the job logs. When we create a release process the
  CHANGELOG will be indexed by semantic version **and** date.
