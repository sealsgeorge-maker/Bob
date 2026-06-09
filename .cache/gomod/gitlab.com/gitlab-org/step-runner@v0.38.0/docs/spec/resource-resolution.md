# Resource Resolution

## Purpose

Resource resolution fetches function implementations from external sources (Git repositories, OCI registries, or local filesystems) and returns a parsed `FunctionDescriptor` containing the compiled spec and definition. Each source type has its own caching and validation strategy to minimize redundant network requests.

## Behavior

### Resolution flow

All resource types implement a common resource interface. Resolution begins when the runner calls fetch on the resource, passing a context and an interpolation context for expression expansion. Every resource type ultimately delegates to a filesystem resource loader to load and parse the function spec from a directory on disk.

### Git resolution

1. The URL is interpolated using the expression context (supporting dynamic URLs).
2. All git fetches are serialized within a process (only one git fetch runs at a time).
3. Credentials are extracted from the URL and stripped from the clone URL.
4. The URL is parsed into a transport endpoint, and the host+path is escaped to produce a cache-safe directory name.
5. The fetcher checks for a cached SHA mapping for the requested version reference:
   - If a cached SHA exists and cached content exists for that SHA, the fetcher contacts the remote to verify the SHA is still current. If it matches, the cached directory is returned. If the remote SHA differs, the new SHA is recorded and the new content is fetched.
   - If no cached content exists, a fresh clone/fetch is performed.
6. The bare repository is either cloned (mirror clone with optional shallow depth) or updated via fetch.
7. The version is resolved to a commit SHA by searching (in order): tags (annotated then lightweight), branches, then commit objects (full or prefix match with a minimum of 4 characters).
8. The SHA-to-directory mapping is stored in a `.refs/<version>.sha` file.
9. Content is checked out atomically: files are written to a temp directory, then renamed to the final SHA-based path.
10. The resulting directory is passed to the filesystem resource loader for spec loading.

### OCI resolution

1. The registry, repository, and tag fields are each interpolated using the expression context.
2. A named reference is parsed from the interpolated components.
3. If the tag is not a fully qualified semver (`major.minor.patch` or `major.minor.patch-release`), the client queries the remote registry for the `org.opencontainers.image.version` annotation and resolves the tag to its full semver form.
4. The annotated version is validated against the requested tag using partial version matching (e.g., requesting `1.2` is satisfied by `1.2.7` but not `1.3.0`). Digest references always pass validation. The `latest` tag always passes validation.
5. The image index manifest is fetched, and a platform-matching manifest is selected. The platform search order is: the host platform first, then `generic/generic` as a fallback.
6. The matched image is downloaded and its layers are extracted to disk.
7. If caching is enabled, the extracted directory is moved to a deterministic cache path derived from the image reference. Only fully qualified references (digest or `major.minor.patch` tags) are cached. Partial version tags (`1`, `1.2`, `latest`) are not cached.
8. The resulting directory is passed to the filesystem resource loader for spec loading.

### Local/filesystem resolution

1. The step path is interpolated using the expression context.
2. If the path is absolute, it is used directly. If relative, it is joined with the working directory.
3. The function spec file is loaded from `<resolved-path>/<filename>`.
4. If the filename is `func.yml` and the file does not exist, a fallback to `step.yml` in the same directory is attempted.
5. The YAML file is read and parsed into a spec and step definition, which are then compiled into their protobuf representations.
6. A function descriptor is returned containing the compiled spec, compiled definition, and the resolved directory path.

### Dynamic resolution

1. The short reference string is interpolated using the expression context.
2. The interpolated string is compiled as a short reference (see function-references spec) to produce a reference protobuf message.
3. The reference is parsed to create a concrete resource (which could be any type: git, OCI, local, etc.).
4. `Fetch` is called on the resulting resource to complete resolution.

This allows step references to be computed at runtime from prior step outputs or other expressions.

## Constraints

- The `zip` protocol is defined in the protobuf enum but is not implemented. Attempting to resolve a zip reference produces an error.
- Git resolution requires network access for every fetch (even cache hits) because the fetcher always contacts the remote to verify the cached SHA is current.
- OCI resolution requires network access to pull images and resolve non-semver tags.
- OCI images must contain an `org.opencontainers.image.version` annotation with a valid semver value. Images without this annotation are rejected.
- OCI caching only applies to fully qualified references (digest or `major.minor.patch` tags). Partial version tags are always re-fetched.
- There is no cache expiration or eviction for either git or OCI caches.
- Git fetches are serialized within a process. Concurrent requests block until the current fetch completes.
- Authentication for git uses HTTP basic auth extracted from the URL. Authentication for OCI uses a keychain that looks up credentials from the environment.

## Edge Cases

- **Cache miss**: If no cached content exists for a git SHA or OCI reference, the content is fetched from the remote and written to the cache directory atomically (temp directory + rename).
- **Stale cache (git)**: When a mutable ref (branch or non-annotated tag) points to a new SHA, the fetcher detects the mismatch during the remote check, records the new SHA, and either uses existing content for that SHA or checks out fresh content.
- **Network failure (git)**: If the bare repository does not exist locally and the network is unavailable, cloning fails and an error is returned. If the repository exists but fetch fails, an error is returned (there is no fallback to stale cache on network failure). Context cancellation is detected and reported as a timeout.
- **Invalid digest/version (OCI)**: If the annotated image version does not satisfy the requested tag, the fetch is rejected with an error. For example, requesting tag `1.2` but finding annotated version `2.0.0` fails.
- **No matching platform (OCI)**: If no image manifest matches the host platform or the `generic/generic` fallback, resolution fails with an error listing the requested platforms.
- **Concurrent fetches (git)**: All git operations are serialized. Concurrent requests for the same or different repositories queue until the current operation completes.
- **func.yml fallback**: If `func.yml` does not exist at the resolved path, `step.yml` is tried as a fallback. If neither exists, resolution fails.
- **Annotated vs lightweight tags (git)**: Annotated tags are resolved to their target commit's hash via the tag object. Lightweight tags use the reference hash directly.
- **Partial SHA match (git)**: Commit SHAs can be matched by prefix, with a minimum of 4 characters. The first matching commit is used.

## Dependencies

- **function-references**: Provides the reference compilation and protocol dispatch that determines which resource type to use.
