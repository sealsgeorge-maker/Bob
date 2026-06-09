# Creating a Spec

A spec should describe **what** the feature does and **why**, not how the current code implements it. Imagine someone deleting the codebase and rebuilding from the specs alone — the spec should guide them without biasing toward any particular implementation.

Avoid language-specific type names, function signatures, concurrency primitives, protobuf field numbers, and implementation pattern names. Describe behavior and contracts, not code.

## Practices

- **One source of truth**: When two specs share behavior, one should be the authority and the other should reference it via the Dependencies section. Don't repeat the same rules in multiple places.
- **One feature per spec**: Each spec should cover one cohesive feature. If a spec is growing too large, split it. If it's only a few lines, consider whether it belongs as a section in a parent spec.
- **Group related specs**: When several specs share a parent concept, put them in a subdirectory with a README that covers the shared behavior (see `func_ref/` for an example). The child specs then only document what's unique to them.

## Template

Copy the template below into a new file, fill in each section, then add an entry to the [spec manifest](README.md#spec-manifest).

```markdown
# <Feature Name>

## Purpose

What this feature does and why it exists. 1-3 sentences.

## Behavior

How the feature works, described precisely enough that an engineer could
implement it from scratch. Cover normal flow, key decision points, and
ordering guarantees.

## Interface

How other components or users interact with this feature:

- YAML syntax (if user-facing)
- Protobuf messages (if relevant, without field numbers)
- gRPC methods (if API-level)

## Constraints

Hard rules, invariants, and boundaries. What must always be true,
what is explicitly not supported, and any security considerations.

## Edge Cases

Known tricky scenarios and how they're handled.

## Dependencies

Which other spec'd features this one depends on or interacts with.
```
