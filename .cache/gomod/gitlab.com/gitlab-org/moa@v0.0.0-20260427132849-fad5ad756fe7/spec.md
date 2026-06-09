# Moa Language Specification

Moa is an expression language and superset of JSON. Every Moa input evaluates to a single value. There are no statements or control flow constructs.

```
{
  full_name: first + " " + last,
  display_name: nickname || first,
  is_admin: role == "admin",
  greeting: "Hello ${{ first }}, you have ${{ str(count) }} messages",
  urgent: count > 0 && priority == "high"
}
```

## Types

Moa has seven value types.

| Kind     | Description                            |
|----------|----------------------------------------|
| `null`   | The absence of a value.                |
| `bool`   | `true` or `false`.                     |
| `number` | 64-bit IEEE 754 floating-point.        |
| `string` | UTF-8 encoded text.                    |
| `array`  | Ordered, zero-indexed sequence.        |
| `object` | Ordered map of string keys to values.  |
| `func`   | Callable function value.               |

### Truthiness

Every value is truthy or falsy. Logical operators (`&&`, `||`, `!`) use truthiness.

| Kind     | Truthy when          | Falsy when           |
|----------|----------------------|----------------------|
| `null`   | Never                | Always               |
| `bool`   | `true`               | `false`              |
| `number` | Not `0` and not `-0` | `0`, `-0`            |
| `string` | Length > 0           | Empty string `""`    |
| `array`  | Length > 0           | Empty array `[]`     |
| `object` | Length > 0           | Empty object `{}`    |
| `func`   | Always               | Never                |

### Comparison

**Equality** (`==`, `!=`) is defined on all values. Values of different types are never equal — `1 == "1"` is `false`. Same-type equality is defined per kind:

- `null` — all null values are equal.
- `bool`, `number`, `string` — by value.
- `array` — equal if same length and corresponding elements are equal.
- `object` — equal if same length, same keys, and corresponding values are equal. Insertion order does not affect equality.
- `func` — equal only if they are the same function.

**Ordering** (`<`, `<=`, `>`, `>=`) is defined on:

- `bool` — `false < true`.
- `number` — numeric ordering.
- `string` — lexicographic (Unicode codepoint) ordering.
- `array` — element-wise, left to right, with length as a tie-break so that a shorter array is less than a longer array sharing its prefix. Each corresponding pair of elements is subject to these ordering rules recursively.

Ordering is an error for `null`, `object`, and `func` values, and for operands of different types. The rule applies recursively to arrays: `[1, "a"] < [1, 2]` is an error at position `1` (string vs. number), and `[{k: 1}] < [{k: 2}]` is an error because objects are not orderable. Arrays may only be ordered against each other when every corresponding element pair is itself orderable under these rules.

### String Coercion

When a value appears in a string template, it is coerced to a string:

| Kind     | Representation                  |
|----------|---------------------------------|
| `null`   | `<null>` (angle brackets make null visually distinct from a literal `"null"` string) |
| `bool`   | `true` or `false`               |
| `number` | Shortest representation that preserves the value (scientific notation for large or small numbers) |
| `string` | The string itself               |
| `array`  | JSON representation             |
| `object` | JSON representation             |
| `func`   | `<func>`                        |

### Length

Strings, arrays, and objects have length. String length counts Unicode codepoints, not bytes.

## Literals

All valid JSON is valid Moa.

### Null

```
null
```

### Booleans

```
true
false
```

### Numbers

| Form                | Example          |
|---------------------|------------------|
| Integer             | `42`, `0`        |
| Decimal             | `3.14`, `0.5`    |
| Scientific notation | `1e10`, `1.5e-3` |

All numbers are floating-point. There is no separate integer type.

`Infinity` and `NaN` can arise from arithmetic (e.g. `1e308 * 10` overflows to `Infinity`, `Infinity - Infinity` produces `NaN`). Division by zero is a runtime error rather than producing `Infinity`. `NaN` is not equal to itself.

### Strings

Strings can use double or single quotes.

**Double-quoted** (`"..."`) — supports escape sequences and template interpolation.

**Single-quoted** (`'...'`) — only `\'` and `\\` escapes. No template interpolation.

#### Escape Sequences (double-quoted)

| Sequence  | Meaning          |
|-----------|------------------|
| `\\`      | Backslash        |
| `\"`      | Double quote     |
| `\/`      | Forward slash    |
| `\${{`    | Literal `${{` (suppresses template opening) |
| `\n`      | Newline          |
| `\r`      | Carriage return  |
| `\t`      | Tab              |
| `\b`      | Backspace        |
| `\f`      | Form feed        |
| `\uXXXX`  | Unicode codepoint (4 hex digits) |

### Arrays

```
[expr, expr, ...]
```

Zero or more expressions. Trailing comma permitted.

### Objects

```
{key: expr, key: expr, ...}
```

Trailing comma permitted. Keys can be:

- **Bare identifiers** — treated as string keys (`{name: 1}` has key `"name"`).
- **String literals** — explicit string key (`{"my-key": 1}`).
- **Computed keys** — parenthesized expression (`{(variable): 1}`).

All keys become strings. Duplicate keys: last value wins. Insertion order is preserved.

### Reserved Words

The following cannot be used as identifiers.

**Keywords** — words with defined meaning in the language:

`false`, `null`, `root`, `self`, `true`

**Reserved for future use:**

`array`, `as`, `break`, `case`, `const`, `continue`, `default`, `else`, `fallthrough`, `float`, `for`, `func`, `function`, `goto`, `if`, `import`, `in`, `int`, `let`, `loop`, `map`, `namespace`, `number`, `object`, `package`, `range`, `return`, `string`, `struct`, `switch`, `type`, `var`, `void`, `while`

Reserved words may be used as object keys.

## Operators

### Precedence

From highest to lowest. Same-level operators evaluate left-to-right unless noted.

| Precedence | Operators                                    | Associativity | Description    |
|------------|----------------------------------------------|---------------|----------------|
| 1          | `.`, `[]`, `()`                               | Left          | Access & call  |
| 2          | `!`, `-` (unary), `+` (unary)                | Right         | Unary          |
| 3          | `*`, `/`, `%`                                 | Left          | Multiplicative |
| 4          | `+`, `-`                                      | Left          | Additive       |
| 5          | `==`, `!=`, `<`, `<=`, `>`, `>=`              | Left          | Comparison     |
| 6          | `&&`                                          | Left          | Logical AND    |
| 7          | `\|\|`                                        | Left          | Logical OR     |

Parentheses `(expr)` override precedence.

### Unary Operators

| Operator | Operand  | Result                                            |
|----------|----------|---------------------------------------------------|
| `!`      | Any      | `true` if operand is falsy, else `false`.         |
| `-`      | `number` | Numeric negation. Error on non-numbers.           |
| `+`      | `number` | Returns the value unchanged. Error on non-numbers.|

```
!true     → false
!""       → true
-5        → -5
```

### Arithmetic Operators

All require both operands to be `number`, except `+` which also supports strings.

| Operator | Types             | Result                              |
|----------|-------------------|-------------------------------------|
| `+`      | `number + number` | Addition.                           |
| `+`      | `string + string` | Concatenation.                      |
| `-`      | `number - number` | Subtraction.                        |
| `*`      | `number * number` | Multiplication.                     |
| `/`      | `number / number` | Division. Error if divisor is zero. |
| `%`      | `number % number` | Modulo. Error if divisor is zero.   |

Mismatched types are a runtime error. The `+` operator does not perform implicit type conversion — `1 + "2"` is an error.

```
2 + 3          → 5
"hello" + " "  + "world" → "hello world"
10 % 3         → 1
10 / 0         → error: division by zero
```

### Comparison Operators

Return a `bool`. See [Comparison](#comparison) for ordering rules.

| Operator | Meaning            |
|----------|--------------------|
| `==`     | Equal.             |
| `!=`     | Not equal.         |
| `<`      | Less than.         |
| `<=`     | Less than or equal.|
| `>`      | Greater than.      |
| `>=`     | Greater than or equal.|

```
1 == 1              → true
1 == "1"            → false  (different types are never equal)
"a" < "b"           → true
[1, 2] < [1, 3]     → true
"5" < 10            → error: cannot order string and number
{a: 1} < {a: 2}     → error: cannot order objects
[1, "a"] < [1, 2]   → error: cannot order string and number at position 1
[{a: 1}] < [{a: 2}] → error: cannot order objects at position 0
```

### Logical Operators

Short-circuit evaluation. Return one of their operands, not necessarily a `bool`.

| Operator | Behavior                                                                |
|----------|-------------------------------------------------------------------------|
| `&&`     | Returns the left operand if falsy, otherwise the right operand.         |
| `\|\|`   | Returns the left operand if truthy, otherwise the right operand.        |

```
"a" || "b"     → "a"    (left is truthy, returned as-is)
"" || "default" → "default"  (left is falsy, right returned)
null && "b"    → null   (left is falsy, returned as-is)
"a" && "b"     → "b"    (left is truthy, right returned)
```

`a \|\| b` serves as a default-value pattern: if `a` is falsy, the result is `b`.

## Identifiers

An identifier is a name that resolves to a value from the evaluation environment.

### Syntax

A sequence of letters, digits, and underscores, starting with a letter or underscore. Cannot be a reserved word.

### Resolution

Expressions are evaluated against an environment — an object value provided by the caller. An identifier is looked up as a key in that object.

```
env = {name: "moa", version: 2}

name      → "moa"
version   → 2
unknown   → error: attribute not found
```

If the identifier is not found, evaluation produces a runtime error. The same applies to property access on objects — `obj.missing` is an error, not `null`. This prevents typos and absent fields from silently propagating null through an expression.

## Self & Root

`self` and `root` are keywords for referencing objects during their own construction, enabling fields to depend on sibling or ancestor fields.

Unlike identifiers, which resolve against the evaluation environment (values supplied by the caller), `self` and `root` refer to the object currently being built.

### `self`

`self` refers to the object currently being constructed. It allows a field to reference other fields in the same object.

```
{
  first: "Jane",
  last: "Doe",
  full: self.first + " " + self.last
}
→ {first: "Jane", last: "Doe", full: "Jane Doe"}
```

Fields are lazily evaluated, so forward references work — a field can reference fields defined after it:

```
{a: self.b, b: 1}
→ {a: 1, b: 1}
```

Each object literal has its own `self`. In nested objects, `self` refers to the innermost enclosing object:

```
{
  x: 1,
  inner: {y: 2, sum: self.y + 1}
}
→ {x: 1, inner: {y: 2, sum: 3}}
```

`self` can be used in computed key expressions:

```
{a: "key", (self.a): "value"}
→ {a: "key", key: "value"}
```

### `root`

`root` refers to the outermost enclosing object. It allows deeply nested fields to reference top-level fields.

```
{
  registry: "docker.io",
  service: {image: root.registry + "/app"}
}
→ {registry: "docker.io", service: {image: "docker.io/app"}}
```

`root` is bound at object boundaries. Arrays and other non-object constructs between a field and the outer object are traversed transparently:

```
{
  prefix: "item",
  items: [
    {name: "a", ref: root.prefix + "-a"},
    {name: "b", ref: root.prefix + "-b"}
  ]
}
→ {
  prefix: "item",
  items: [
    {name: "a", ref: "item-a"},
    {name: "b", ref: "item-b"}
  ]
}
```

If the outermost construct is not an object (for example, a top-level array), each object inside it is its own `root`:

```
[
  {a: 1, b: root.a},
  {a: 2, b: root.a}
]
→ [{a: 1, b: 1}, {a: 2, b: 2}]
```

Sibling array elements cannot reach each other through `root`. To share values across siblings, wrap the array in an enclosing object and reference through it, as in the previous example.

If there is no nesting, `root` and `self` refer to the same object.

### Circular References

If evaluating a field requires the value of that same field (directly or transitively), a runtime error is produced:

```
{a: self.a}             → error: circular reference
{a: self.b, b: self.a}  → error: circular reference
```

Bare `self` or `root` (used as a value, not as the receiver of property access) is not circular. The cycle rule only triggers when evaluating a field requires evaluating that same field — a bare reference returns the object without forcing any of its fields:

```
{copy: self, x: 1}.copy.x → 1
```

### Context

`self` and `root` are only meaningful inside an object literal. Using them outside an object is a runtime error.

## Property Access & Indexing

### Dot Notation

```
expr.name
```

Accesses a property by name on an object. Equivalent to `expr["name"]`. Only valid on objects. Missing property is a runtime error.

```
{name: "moa"}.name → "moa"
```

### Bracket Notation

```
expr[key_expr]
```

| Target   | Key type | Behavior                                           |
|----------|----------|----------------------------------------------------|
| `object` | `string` | Property lookup.                                   |
| `array`  | `number` | Zero-based index.                                  |
| `string` | `number` | Zero-based character access (single-character string). |

Non-string keys on objects are a runtime error.

Out-of-range indices are a runtime error. Non-integer numeric keys on arrays/strings are an error.

```
[10, 20, 30][1]  → 20
"hello"[0]       → "h"
{"a": 1}["a"]    → 1
```

### Chaining

Access expressions chain left-to-right:

```
{users: [{name: "Ada"}]}.users[0].name → "Ada"
```

## String Templates

Inside a double-quoted string, `${{ expr }}` evaluates the expression and inserts its string representation.

```
"Hello ${{ name }}"
"2 + 2 = ${{ 2 + 2 }}"
```

Multiple interpolations may appear in a single string. Empty `${{ }}` produces an empty string.

Interpolated expressions may themselves contain strings with their own interpolations:

```
"outer ${{ "inner ${{ x }}" }}"
```

### Escaping

`\${{` produces a literal `${{` — the backslash is only significant immediately before `${{`. `\\${{` produces a literal backslash followed by an interpolation.

Single-quoted strings do not support templates.

## Interop Mode

In interop mode, the entire input is treated as a template string — literal text is passed through and `${{ expr }}` regions are evaluated. The input is not wrapped in quotes.

```
Hello ${{ name }}!
```

This allows embedding Moa expressions in other formats (YAML, config files, etc.).

### Native Type Passthrough

When `${{ expr }}` is the entire input with no surrounding text, the expression returns its native type — not a string. This preserves numbers, booleans, objects, and arrays through interop mode:

```
${{ 42 }}         → 42 (number, not "42")
${{ [1, 2, 3] }}  → [1, 2, 3] (array)
Hello ${{ 42 }}   → "Hello 42" (string, because of surrounding text)
```

If the input contains no `${{ }}` delimiters, it evaluates to the original text unchanged. An unclosed `${{` is a parse error.

The host can escape user-provided strings with `EscapeTemplate` to prevent `${{` from being interpreted.

## Functions

A function is called by following a callable expression with parenthesized arguments:

```
func_name(arg1, arg2)
```

The callee must be a `func` value. Calling a non-function is a runtime error.

### Parameters

Arguments are positional. Functions may declare type constraints on parameters — mismatched types produce a runtime error.

Parameters may have default values (optional parameters come after required ones). The last parameter may be variadic, accepting zero or more arguments.

### Standard Library

#### `str(val) → string`

Converts any value to its string representation. See [String Coercion](#string-coercion).

```
str(42)   → "42"
str(true) → "true"
str(null) → "<null>"
```

#### `num(val) → number`

Parses a string into a number. Accepts integer, decimal, scientific notation, `"Inf"`, `"-Inf"`, and `"NaN"`. Leading `+` is permitted. Error if invalid.

```
num("42")   → 42
num("3.14") → 3.14
num("Inf")  → Infinity
num("abc")  → error
```

#### `bool(val) → bool`

Converts any value to a boolean via truthiness. See [Truthiness](#truthiness).

```
bool(1)  → true
bool(0)  → false
bool("") → false
```

## Marks

Marks are opaque 16-bit flags that values carry through evaluation. They enable the host to tag values with metadata (e.g. "sensitive") and have it propagate through operations.

- Marks propagate via bitwise OR: if either operand is marked, the result inherits both.
- Marks are not considered in equality or comparison.
- Marks propagate recursively through containers when the host explicitly requests recursive mark inspection.
- There is no Moa syntax to create or inspect marks — they are a host-level concept.
