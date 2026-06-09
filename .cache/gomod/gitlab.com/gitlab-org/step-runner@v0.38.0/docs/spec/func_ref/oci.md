# Function Reference: OCI

## Purpose

OCI references pull function implementations from OCI container registry images. They support both a compact short form and a structured full form.

## Behavior

### Short reference

The string is tested as an OCI reference (`[registry/]repository[:tag] [path/to/file.yml]`). A registry must be present; if missing, parsing fails and falls through to Git. The tag defaults to `latest`. The optional second space-separated token specifies a path and filename within the image.

### Full reference

Requires `registry` and `repository`. Optional `tag` (defaults to `latest`), `dir`, and `file` (defaults to `func.yml`).

### Resolution

The OCI resource loader pulls the function spec from an OCI registry image.

## Interface

### YAML syntax

Short form:

```yaml
func: registry.example.com/repo:tag path/to/func.yml
```

Full form:

```yaml
func:
  oci:
    registry: registry.example.com
    repository: my/image
    tag: v2.0            # optional, defaults to latest
    dir: path/to/step    # optional
    file: custom.yml     # optional, defaults to func.yml
```

## Constraints

- OCI short references require an explicit registry. There is no default registry.
- The tag defaults to `latest` when not specified.

## Edge Cases

- **Ambiguous short references**: A string that could be either OCI or Git is first attempted as OCI. If OCI parsing fails (e.g., no registry), it falls through to Git parsing. For example, `myorg/myrepo@v1` has no registry component, so OCI parsing fails and it is resolved as a Git reference instead. To force OCI resolution, include an explicit registry: `registry.example.com/myorg/myrepo:v1`.
- **OCI path with YAML extension**: If the last segment of the optional OCI path ends with `.yml` or `.yaml`, it is treated as the filename rather than a path component.
