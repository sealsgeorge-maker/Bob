# Function References

## Purpose

Function references are the URI-based system for locating function implementations. Every step invocation contains a reference that tells the runner where to find the function's spec and definition -- whether that is a local file, a Git repository, an OCI registry, an in-process builtin, or an inline definition.

## Reference compilation

A step's `func:` value is compiled into a reference protobuf message. There are two paths depending on how the reference is specified in YAML:

1. **Short reference** (a string value): the string is inspected and dispatched to the appropriate protocol compiler.
2. **Full reference** (a structured YAML object with `git:` or `oci:` keys): explicitly specified fields are read and compiled.

### Short reference resolution order

Short references are resolved by testing the string value against a series of patterns, evaluated in this order:

1. **Dynamic** (`dynamic.md`): contains `${{ ... }}`
2. **Local** (`file.md`): starts with `.`, `/`, or is an absolute path
3. **Builtin** (`builtin.md`): starts with `builtin://`
4. **OCI** (`oci.md`): matches `[registry/]repository[:tag] [path/to/file.yml]`
5. **Git** (`git.md`): fallback, matches `url[/-/path]@version`

### Full reference resolution

Full references use an explicit YAML structure with either a `git:` or `oci:` key (mutually exclusive). Specifying both is an error. Specifying neither is also an error.

### Protocol dispatch

Once a reference is compiled into a reference message, the protocol field is used to dispatch to the appropriate resource type:

| Protocol | Description | Spec |
|----------|-------------|------|
| `local` | Local filesystem | `file.md` |
| `git` | Git repository | `git.md` |
| `oci` | OCI registry | `oci.md` |
| `dynamic` | Runtime-evaluated | `dynamic.md` |
| `spec_def` | Inline definition | `inline.md` |
| `function` | Builtin function | `builtin.md` |

An unrecognized protocol value produces an error.

## Shared behavior

### Default filename

All protocols that reference a file default to `func.yml` as the filename when none is explicitly provided. The default is applied at compile time, not at resolution time.

### Path handling

The reference message supports two path representations: `path_exp` (a single string expression) and `paths` (a message with repeated string parts). A deprecated `path` field (repeated string) is still supported as a fallback. For the `function` protocol, path parts are joined with `/` (not the OS path separator) because function names are logical identifiers, not filesystem paths.

### URL scheme defaulting

URLs without an explicit scheme (`http://` or `https://`) are given `https://` by default.

## Interface

### Protobuf

- `StepReferenceProtocol` enum: `local`, `git`, `zip`, `oci`, `dynamic`, `spec_def`, `function`.
- `Step.Reference` message: carries `protocol`, `url`, `path` (deprecated), `filename`, `version`, `registry`, `repository`, `tag`, `specDef`, and the `step_path` oneof (`path_exp` or `paths`).

## Constraints

- The `zip` protocol is defined in the protobuf enum but is not supported by the resource parser. Referencing it produces an error.

## Dependencies

- **resource-resolution**: Compiled references are handed to the resource resolution system to fetch function specs and definitions.
