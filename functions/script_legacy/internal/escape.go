package internal

import (
	"fmt"
	"strings"
)

const hextable = "0123456789abcdef"

// EscapeForAnsiC escapes a string for use inside a printf '%b' double-quoted argument.
// Control characters and non-ASCII bytes are hex-escaped to prevent terminal manipulation.
// This prevents jobs from clearing the screen or rewriting logs using ANSI escape sequences.
// Matches GitLab Runner's ShellEscape behavior.
//
// printf '%b' interprets backslash sequences (\n, \t, \033, \x1b, \e, etc.), which means
// user content containing these patterns would be incorrectly interpreted as escape codes.
// To display them literally, we must escape backslashes through two interpretation layers:
//
//	Input:         \033
//	After escape:  \\\\033   (4 backslashes in Go string = 4 actual backslashes)
//	After shell:   \\033     (shell consumes one layer: \\\\ → \\)
//	After printf:  \033      (printf %b consumes one layer: \\ → \, then 033 is literal)
//
// For regular backslashes not followed by printf-interpreted sequences, we only need
// two backslashes (\\) since printf won't interpret what follows.
//
// Shell metacharacters ($, ", `) must also be escaped because the escaped output is
// placed inside double-quoted arguments (printf '%b' "..."). Without escaping:
//   - $ triggers variable expansion ($HOME → /root)
//   - " breaks the quoting boundary
//   - ` triggers command substitution (`date` → "Mon Mar 18 ...")
//
// Note: backtick escaping (\`) is also harmless inside $'...' (ANSI-C quoting used by
// command_formatter.go), where \` simply produces a literal backtick.
//
//nolint:gocognit
func EscapeForAnsiC(s string) string {
	var buf strings.Builder

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			if i+1 < len(s) {
				next := s[i+1]
				// Case-insensitive ASCII comparison using bitwise OR:
				// Setting bit 5 (0x20) converts uppercase A-Z to lowercase a-z.
				// Example: 'X' (0x58) | 0x20 = 'x' (0x78)
				nextLower := next | 0x20
				switch {
				case next >= '0' && next <= '7',
					nextLower == 'x',
					nextLower == 'e',
					nextLower == 'u',
					nextLower == 'n',
					nextLower == 'r',
					nextLower == 't',
					nextLower == 'a',
					nextLower == 'b',
					nextLower == 'f',
					nextLower == 'v':
					// Sequences that printf '%b' would interpret:
					// - Octal: \0-\7 (e.g., \033 for ESC)
					// - Hex: \xHH (e.g., \x1b for ESC)
					// - Unicode: \uHHHH (e.g., \u001b for ESC)
					// - Bash ESC: \e
					// - Control chars: \n, \r, \t, \a, \b, \f, \v
					// Output 4 backslashes to survive shell + printf interpretation
					buf.WriteString("\\\\\\\\")
				case next == '\\':
					// Two consecutive backslashes: output 4 to preserve both
					buf.WriteString("\\\\\\\\")
					i++ // Skip next backslash, already handled
				default:
					// Backslash not followed by printf-interpreted char
					buf.WriteString("\\\\")
				}
			} else {
				// Trailing backslash
				buf.WriteString("\\\\")
			}
		case '\'':
			buf.WriteString("\\'")
		case '\n':
			buf.WriteString("\\n")
		case '\r':
			buf.WriteString("\\r")
		case '\t':
			buf.WriteString("\\t")
		case '\a':
			buf.WriteString("\\a")
		case '\b':
			buf.WriteString("\\b")
		case '\f':
			buf.WriteString("\\f")
		case '\v':
			buf.WriteString("\\v")
		case '$':
			buf.WriteString(`\$`)
		case '"':
			buf.WriteString(`\"`)
		case '`':
			buf.WriteString("\\`")
		default:
			if c < 0x20 || c >= 0x7F {
				buf.WriteString(fmt.Sprintf("\\x%c%c", hextable[c>>4], hextable[c&0x0f]))
			} else {
				buf.WriteByte(c)
			}
		}
	}

	return buf.String()
}

// EscapeForPosix escapes a string for use in POSIX double-quoted strings.
// Matches GitLab Runner's PosixShellEscape behavior.
// Escapes: `, ", \, $
func EscapeForPosix(s string) string {
	if s == "" {
		return "''"
	}

	var buf strings.Builder
	needsQuoting := false

	for _, r := range s {
		switch r {
		case '`', '"', '\\', '$':
			buf.WriteRune('\\')
			buf.WriteRune(r)
			needsQuoting = true
		case ' ', '!', '#', '%', '&', '(', ')', '*', '<', '=', '>', '?', '[', '|':
			buf.WriteRune(r)
			needsQuoting = true
		default:
			buf.WriteRune(r)
		}
	}

	if needsQuoting {
		return `"` + buf.String() + `"`
	}

	return buf.String()
}
