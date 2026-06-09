# OCI Build

## Purpose

The OCI build step assembles a multi-platform OCI container image index from source artifacts and produces a portable tar archive. It is registered as `function/oci/build` and also under the legacy name `step/oci/build` for backwards compatibility.

## Behavior

1. **Parse inputs**: The step reads `version` (a semantic version string), `platforms` (a struct mapping platform names to their files and metadata), and an optional `common` struct (files shared across all platforms). The `version` must be a valid semantic version (`major.minor.patch[-release]`). Platform names must be in `os/arch` format (e.g., `linux/amd64`). Each platform and common entry declares a `files` map of source-path to destination-path pairs, resolved relative to the project directory.
2. **Create platform images**: For each declared platform, the factory merges the common artifacts with the platform-specific artifacts and creates an OCI image containing those files as layers. All images share the same creation timestamp.
3. **Create image index**: The per-platform images are assembled into a single OCI image index annotated with the semantic version (`org.opencontainers.image.version`).
4. **Pack archive**: The OCI image index directory is packed into a tar archive named `function-image.tar` in the project directory.
5. **Write outputs**: Three outputs are written:
   - `digest` (struct): contains `algorithm`, `hash`, and `value` fields from the image index digest.
   - `archive` (struct): contains `name` (the archive filename) and `size` (bytes).
   - `version` (string): the semantic version string that was used for the build.

## Interface

### Inputs

| Name | Type | Required | Default | Description |
|------|------|----------|---------|-------------|
| `version` | string | yes | -- | Semantic version (`major.minor.patch[-release]`) |
| `platforms` | struct | yes | -- | Map of `os/arch` to platform config (see below) |
| `common` | struct | no | `null` | Files shared across all platforms |

Platform struct fields:
- `files` (map[string]string): source path to container destination path
- `os.version` (string, optional): OS version
- `os.features` ([]string, optional): OS features
- `variant` (string, optional): architecture variant (e.g., `v8`)
- `features` ([]string, optional): CPU features

Common struct fields:
- `files` (map[string]string): source path to container destination path

### Outputs

| Name | Type | Description |
|------|------|-------------|
| `digest` | struct | `{ algorithm, hash, value }` of the image index |
| `archive` | struct | `{ name, size }` of the tar archive |
| `version` | string | The version that was built |

## Constraints

- The `version` input must conform to semantic versioning (`major.minor.patch` with an optional `-release` suffix). Non-conforming values are rejected at input parsing.
- Platform names must be exactly `os/arch`. A platform cannot be defined more than once.
- At least one platform must be defined in the `platforms` input.

## Edge Cases

- **Duplicate platform definition**: If the same `os/arch` appears twice in the `platforms` struct, the build step returns an error before any image is created.
- **Empty source or destination path**: File mappings with blank source or destination paths are rejected during input parsing.

## Dependencies

- **builtin-functions**: The OCI build step is registered as a builtin function and follows the builtin function lifecycle (registration, lookup, execution, panic recovery).
- **inputs-outputs**: Build inputs are parsed from the step context. Build outputs are written to the output file as newline-delimited JSON.
