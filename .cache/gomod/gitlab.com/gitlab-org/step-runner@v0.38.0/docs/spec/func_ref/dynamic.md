# Function Reference: Dynamic

## Purpose

Dynamic references defer function resolution until runtime, when expressions are expanded. Any reference containing `${{ ... }}` is treated as dynamic regardless of other content.

## Behavior

If the string contains an expression (`${{ ... }}`), the protocol is `dynamic` and the entire string is stored as the URL. Resolution is deferred until expressions are expanded at runtime, at which point the resolved value is re-parsed as a concrete reference type.

The dynamic resource loader handles the deferred resolution.

## Interface

### YAML syntax

```yaml
func: ${{ steps.prev.outputs.ref }}
```

## Constraints

- The expression pattern takes priority over all other reference types during short reference resolution.

## Edge Cases

- **Expression in reference**: Any reference containing `${{ ... }}` is treated as dynamic regardless of other content. Even a reference that looks like a valid local path or Git URL will be treated as dynamic if it contains an expression.
