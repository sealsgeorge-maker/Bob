# Function Reference: Builtin

## Purpose

Builtin references look up a compiled-in function by name from the in-process registry. They use the `builtin://` URI scheme.

## Behavior

### Short reference

If the string starts with `builtin://`, the protocol is `function`. The portion after the prefix becomes the function name stored in the path.

### Resolution

The function resource loader looks up the named function from the function repository, returning its spec and constructing a function descriptor with definition type `function_def`.

## Interface

### YAML syntax

```yaml
func: builtin://script
```

## Dependencies

- **builtin-functions**: The `function` protocol routes to the builtin function registry for in-process step implementations.
