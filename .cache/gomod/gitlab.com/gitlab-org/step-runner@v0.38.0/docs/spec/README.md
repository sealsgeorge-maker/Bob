# Step Runner Spec

## Glossary

This glossary provides definitions for terms related to GitLab Functions.

**Function**
A reusable, self-contained package of CI/CD logic. A function contains platform-specific compiled code, a specification that defines its inputs and outputs, and a definition that describes what the function does. The function can run a command or compose other functions.

**Step**
A single invocation of a function within a sequence of nested steps. A step includes a name, the function reference, any inputs provided, and any environment variables set for that invocation.

**Inputs**
Named values you pass into a function when you invoke it as a step. Inputs are declared in the function specification with a type and optional default value.

**Outputs**
Named values a function returns after it runs. Outputs are declared in the function specification and written to the output file during execution.

**Environment variables**
Variables available to a function at runtime. Environment variables can come from the operating system process environment, runner, function definition, step invocation, or a previously run function that exported them.

**Exec function**
A function that runs a system command directly, mapping to an OS-level process invocation.

**Nested function**
A function that composes sub-steps that are run sequentially, with inter-step data flow through expressions.

**Builtin function**
A compiled-in Go function that runs in-process, providing core capabilities like script execution and OCI operations.

**Exports**
Environment variables that a step propagates outward to subsequent steps at the job level.

**Function reference**
The mechanism by which a step locates the function it invokes. Can be a Git URL, OCI image, local path, builtin name, or dynamic expression.

**Environment scope**
A layer in the environment variable visibility hierarchy. Scopes form a chain (OS → global → run → step → sub-step) where inner scopes override outer ones.

## Creating a spec

See [creating-a-spec.md](creating-a-spec.md).

## Spec Manifest

| File | Feature | Description |
|------|---------|-------------|
| `architecture.md` | Architecture | End-to-end execution pipeline, YAML document structure, compilation pipeline ordering, and concurrency model. |
| `func_type/exec.md` | Exec functions | Execute a system command as the implementation of a step, mapping directly to an OS-level process invocation. |
| `func_type/nested.md` | Nested functions | Compose multiple sub-steps into a single function by executing them sequentially with inter-step data flow. |
| `func_type/builtin.md` | Builtin functions | Compiled-in Go step implementations that run in-process, providing core capabilities like script execution and OCI image building. |
| `builtins/script.md` | Script steps | First-class step type for inline shell scripts, compiled into a builtin function invocation with shell selection and env propagation. |
| `builtins/oci-build.md` | OCI build | Builtin step that builds multi-platform OCI container images and produces a portable tar archive. |
| `builtins/oci-publish.md` | OCI publish | Builtin step that pushes OCI images to remote registries with semantic version tags. |
| `builtins/action.md` | Action steps | Deprecated GitHub Actions-style step invocation rewritten into a function call to the action-runner component. |
| `func_ref/README.md` | Function references | Reference compilation, short/full resolution order, protocol dispatch, and shared protobuf types. |
| `func_ref/file.md` | Function ref: local | Resolve functions from local filesystem paths. |
| `func_ref/git.md` | Function ref: git | Fetch functions from Git repositories at a specific revision. |
| `func_ref/oci.md` | Function ref: OCI | Pull functions from OCI container registry images. |
| `func_ref/dynamic.md` | Function ref: dynamic | Defer function resolution until runtime expression expansion. |
| `func_ref/inline.md` | Function ref: inline | Inlined spec and definition produced by compiler keyword rewriting. |
| `func_ref/builtin.md` | Function ref: builtin | Look up compiled-in functions by name from the in-process registry. |
| `resource-resolution.md` | Resource resolution | Fetches function implementations from external sources and returns parsed descriptors, with per-source caching and validation. |
| `expression-evaluation.md` | Expression evaluation | Dynamic value interpolation using `${{ }}` syntax to reference env vars, inputs, outputs, and contextual data at runtime. |
| `environment-scoping.md` | Environment scoping | Lexical scoping system for environment variables where inner scopes override outer scopes and exports propagate globally. |
| `inputs-outputs.md` | Inputs and outputs | Typed interface system for passing data into steps and collecting results, with compile-time validation and runtime resolution. |
| `grpc-api.md` | gRPC API | Service interface exposing RPCs for starting jobs, following logs, querying status, and cleaning up over a Unix domain socket. |
| `job-lifecycle.md` | Job lifecycle | Manages creation, execution, and cleanup of jobs, tracking state transitions and ensuring resource release. |
| `log-streaming.md` | Log streaming | Real-time delivery of stdout/stderr via a file-backed buffer supporting concurrent writes and resumable reads. |
| `ci-integration.md` | CI integration | Bridge between GitLab CI/CD and Step Runner, reading step definitions from the environment or gRPC requests. |
| `schema-validation.md` | Schema validation | Validates and compiles YAML step definitions into protobuf messages, enforcing naming, type, and structural constraints. |
| `cli/run.md` | CLI: run | Execute a step locally for development and testing. |
| `cli/serve.md` | CLI: serve | Start the gRPC server on a Unix domain socket. |
| `cli/ci.md` | CLI: ci | Execute steps within a GitLab CI job environment. |
| `cli/proxy.md` | CLI: proxy | Tunnel gRPC requests between stdin/stdout and a Unix socket. |
| `cli/bootstrap.md` | CLI: bootstrap | Copy the step-runner binary to a destination directory. |
| `reporting.md` | Reporting | Serializes step execution results to structured files for consumption by downstream CI/CD tooling. |
