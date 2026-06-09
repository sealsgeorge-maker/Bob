# OCI Publish

## Purpose

The OCI publish step unpacks an OCI tar archive and pushes it to a remote container registry with semantic version tags. It is registered as `function/oci/publish` and also under the legacy name `step/oci/promote` for backwards compatibility.

## Behavior

1. **Parse inputs**: The step reads `archive` (a path relative to the project directory pointing to the tar archive) and `to_repository` (the target registry/repository, e.g., `registry.example.com/org/image`).
2. **Unpack archive**: The tar archive is unpacked and reconstituted as an OCI image index. The version is extracted from the index manifest's `org.opencontainers.image.version` annotation.
3. **Check for existing version**: The step queries the remote registry for the exact `major.minor.patch` tag. If it already exists, the step fails with an error -- existing versions are never overwritten.
4. **Compute tags**: For a release candidate version (e.g., `1.2.3-rc1`), only the exact version tag is pushed. For a stable release, the step computes which `major`, `major.minor`, `major.minor.patch`, and `latest` tags should be updated based on the versions already published in the repository.
5. **Push**: The image index is pushed to the remote registry once per computed tag.

### Registry authentication

Authentication for remote registry operations (check, list tags, push) is resolved via the `DOCKER_AUTH_CONFIG` environment variable. This variable must contain a Docker config JSON (the same format used by `~/.docker/config.json`). The keychain resolves credentials by matching the target registry. If `DOCKER_AUTH_CONFIG` is unset or empty, anonymous authentication is used.

## Interface

### Inputs

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `archive` | string | yes | Path to the tar archive (relative to project dir) |
| `to_repository` | string | yes | Target registry and repository (e.g., `registry.example.com/org/image`) |

### Outputs

None.

## Constraints

- Image references must include an explicit registry (the Docker Hub default registry is not accepted) and a semantic version tag.
- Publish refuses to overwrite an existing `major.minor.patch` tag in the remote registry. This is enforced by a pre-push existence check.
- Registry authentication is resolved from the environment at call time. There is no mechanism to pass credentials directly as step inputs.

## Edge Cases

- **Missing archive**: If the archive path does not exist or cannot be opened, the publish step fails with an IO error.
- **Version already published**: The publish step checks for the exact `major.minor.patch` tag before pushing. If it exists, the step returns an error rather than silently overwriting.
- **Release candidate tagging**: Release candidates (versions with a `-suffix`) are pushed with only their exact version tag; they do not update major, minor, or latest rolling tags.
- **Anonymous authentication**: If `DOCKER_AUTH_CONFIG` is not set, remote operations proceed with anonymous auth, which will fail for private registries.
- **Missing version annotation**: If the tar archive's OCI index manifest does not contain the `org.opencontainers.image.version` annotation, the publish step fails during unpack.

## Dependencies

- **builtin-functions**: The OCI publish step is registered as a builtin function and follows the builtin function lifecycle (registration, lookup, execution, panic recovery).
- **inputs-outputs**: Inputs are parsed from the step context. No outputs are produced.
