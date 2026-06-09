# Function Reference: Inline

## Purpose

Inline references (`spec_def` protocol) carry a complete function spec and definition directly within the reference message itself, requiring no external fetch or resolution.

## Behavior

The inline resource loader uses the inlined spec and definition directly from the reference message's `specDef` field. No network or filesystem access is needed.

This protocol is used internally by the compiler when a step definition is constructed programmatically (e.g., by the `script:` and `action:` keyword compilation).

## Interface

### Protobuf

The `Step.Reference.specDef` field carries the inlined spec and definition.

## Constraints

- Inline references are not directly expressible in user-authored YAML. They are produced by the compiler during keyword rewriting.
