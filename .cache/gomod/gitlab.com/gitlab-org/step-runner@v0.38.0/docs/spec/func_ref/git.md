# Function Reference: Git

## Purpose

Git references fetch function implementations from a Git repository at a specific revision. They support both a compact short form and a structured full form.

## Behavior

### Short reference

The string is parsed as `url[/-/path]@version`. The URL portion receives an `https://` prefix if no scheme is present. The path is prefixed with `steps/`. The filename defaults to `func.yml`.

Git parsing requires an `@` separator for the version. If no `@` is present, compilation fails.

### Full reference

Requires `url` and `rev`. Optional `dir` (split into path segments) and `file` (overrides the default `func.yml` filename). The URL receives an `https://` prefix if no scheme is present.

### Resolution

The Git resource loader fetches the function spec from a Git repository at the specified revision.

## Interface

### YAML syntax

Short form:

```yaml
func: gitlab.com/group/project/-/path@v1.0
```

Full form:

```yaml
func:
  git:
    url: gitlab.com/group/project
    rev: v1.0
    dir: path/to/step    # optional
    file: custom.yml     # optional, defaults to func.yml
```

## Constraints

- Git short references require an `@` separator; a bare URL without a version is rejected.
- URLs without an explicit scheme are given `https://` by default.
- Git short references automatically prepend `steps/` to the parsed path. This means `gitlab.com/group/project/-/my-step@v1` resolves to the path `steps/my-step` within the repository.

## Edge Cases

- **Multiple `@` in Git references**: The last `@` is treated as the version separator. Everything before it (including earlier `@` characters) is part of the URL.
- **Ambiguous short references**: A string that could be either OCI or Git is first attempted as OCI. If OCI parsing fails (e.g., no registry), it falls through to Git parsing. This means an OCI reference missing its registry will be interpreted as a Git reference.
