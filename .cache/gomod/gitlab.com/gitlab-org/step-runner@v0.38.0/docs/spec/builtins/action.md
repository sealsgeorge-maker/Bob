# Action Steps (Deprecated)

## Purpose

Action steps provide GitHub Actions-style step invocation within GitLab CI pipelines. The `action:` YAML key lets users reference a GitHub Action by name; the compiler rewrites this into a function call to the `action-runner` component, which handles fetching and executing the action. This feature is deprecated and will be removed. It is documented here for migration purposes only.

## Behavior

### Compilation

When the YAML parser encounters an `action:` key on a step, it is rewritten into a function reference before execution:

1. The step's `func` is set to a git reference pointing to `https://gitlab.com/components/action-runner` at revision `main`.
2. Two inputs are injected:
   - `action` -- the action reference string from the YAML (the value of the `action:` key).
   - `inputs` -- the original `inputs` map from the step, passed through as a nested value so the action runner can forward them to the GitHub Action.
3. The original `action` field is cleared.

Compilation rejects an `action:` step if it also specifies `func` (or the deprecated `step:` key), or `script:` -- these are mutually exclusive.

### Validation

A step with an `action:` key must have a `name` field. The name must be a valid identifier. An empty or nil action string is treated as absent and skipped during compilation (no function rewrite occurs).

### Execution

After compilation, the step is a regular function invocation targeting the `action-runner` component. The action runner is fetched via the git protocol from its GitLab repository, and it is responsible for:

1. Parsing the `action` input to resolve the GitHub Action reference.
2. Fetching and executing the referenced action.
3. Forwarding the `inputs` map to the action as its input parameters.

The step runner itself has no special execution logic for action steps beyond the compilation rewrite -- all action-specific behavior lives in the external `action-runner` component.

## Interface

### YAML syntax

```yaml
run:
  - name: checkout
    action: actions/checkout@v4

  - name: setup_node
    action: actions/setup-node@v4
    inputs:
      node-version: "20"

  - name: with_env
    env:
      MY_TOKEN: ${{ secrets.GITHUB_TOKEN }}
    action: some-org/some-action@v1
    inputs:
      token: ${{ env.MY_TOKEN }}
```

The `action:` key accepts a string value containing a GitHub Action reference (typically in `owner/repo@ref` format).

## Constraints

- **Deprecated.** This feature will be removed in a future release. Users should migrate to `func:` references.
- **Pinned to `main` revision.** The action-runner component is always fetched at the `main` revision of `https://gitlab.com/components/action-runner`. There is no mechanism to pin to a specific version.
- Validation rules including mutual exclusivity and name requirements are defined in [schema-validation.md](../schema-validation.md).

## Edge Cases

N/A -- this feature is deprecated and no additional edge case documentation is warranted.

## Dependencies

- **function-references**: After compilation, an action step becomes a standard function reference (git protocol). The function reference resolution and execution machinery handles the rest.
