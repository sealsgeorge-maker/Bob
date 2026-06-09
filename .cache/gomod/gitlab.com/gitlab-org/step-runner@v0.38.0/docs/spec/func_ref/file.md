# Function Reference: Local File

## Purpose

Local file references resolve functions from the local filesystem, relative to the working directory. They are the simplest reference type, used when the function definition lives alongside the step definition or elsewhere on disk.

## Behavior

### Short reference

If the string starts with `.`, `/`, or is an absolute filesystem path, the protocol is `local`. The string is split into path segments and a filename (defaulting to `func.yml`).

### Resolution

The filesystem resource loader reads the function spec from a file relative to the working directory.

## Interface

### YAML syntax

```yaml
func: ./path/to/step
func: /absolute/path/to/step
```

## Constraints

- The default filename `func.yml` is applied at compile time.

## Edge Cases

- **Absolute local paths**: Paths starting with `/` are treated as local references. The leading empty string from splitting on `/` is replaced with `/` to preserve the absolute path.
